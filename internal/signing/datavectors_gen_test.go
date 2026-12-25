package signing_test

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/flags"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func ptr[T any](v T) *T { return &v }

func strVariants(names ...string) map[string]signing.TypedValue {
	m := map[string]signing.TypedValue{}
	for _, n := range names {
		m[n] = signing.TypedValue{Type: "string", Value: jsontext.Value(strconv.Quote(n))}
	}
	return m
}

func cond(field, op string, values ...string) signing.Condition {
	c := signing.Condition{Field: field, Op: op}
	if op == "in" {
		c.Values = values
	} else {
		c.Value = &values[0]
	}
	return c
}

func attr(name, op string, values ...string) signing.Condition {
	c := cond("attribute", op, values...)
	c.Name = &name
	return c
}

// vectorFlags are the flags the flags layer evaluates; they also sit in
// every valid data manifest of the file.
func vectorFlags() []signing.Flag {
	return []signing.Flag{
		{Key: "banner", Variants: strVariants("a", "b", "c", "off"), Default: "off", Seed: "seed-banner-00001",
			Rules: []signing.Rule{{Conditions: []signing.Condition{cond("platform", "eq", "android")},
				Split: []signing.Split{{Variant: "a", BasisPoints: 2500}, {Variant: "b", BasisPoints: 7499}, {Variant: "c", BasisPoints: 1}}}}},
		{Key: "checkout.v2", Variants: strVariants("off", "beta", "gold", "new"), Default: "off", Seed: "seed-checkout-0001",
			Rules: []signing.Rule{
				{Conditions: []signing.Condition{cond("channel", "eq", "beta")}, Variant: ptr("beta")},
				{Conditions: []signing.Condition{attr("tier", "in", "gold", "platinum"), cond("platform", "eq", "ios")}, Variant: ptr("gold")},
				{Conditions: []signing.Condition{cond("appVersion", "gte", "2.0.0"), cond("appVersion", "lt", "3.0.0")}, Variant: ptr("new")},
			}},
		{Key: "list_limit", Variants: map[string]signing.TypedValue{
			"low": {Type: "int", Value: jsontext.Value(`10`)}, "mid": {Type: "int", Value: jsontext.Value(`50`)}, "high": {Type: "int", Value: jsontext.Value(`200`)}},
			Default: "low", Seed: "seed-list-limit-01",
			Rules: []signing.Rule{
				{Conditions: []signing.Condition{cond("channel", "in", "staging", "beta")}, Variant: ptr("high")},
				{Conditions: []signing.Condition{}, Split: []signing.Split{{Variant: "low", BasisPoints: 5000}, {Variant: "mid", BasisPoints: 5000}}},
			}},
		{Key: "min_version", Variants: strVariants("old", "mid", "v7"), Default: "mid", Seed: "seed-min-version-1",
			Rules: []signing.Rule{
				{Conditions: []signing.Condition{cond("appVersion", "gte", "7.0.1")}, Variant: ptr("v7")},
				{Conditions: []signing.Condition{cond("appVersion", "lt", "1.2")}, Variant: ptr("old")},
			}},
	}
}

func writeDataVectors(t *testing.T) {
	t.Helper()
	keys := map[string]*ecdsa.PrivateKey{}
	ids := map[string]string{}
	for _, n := range []string{"rootA", "contentA", "contentA2", "deployA", "rootB", "contentB", "deployB"} {
		k, err := signing.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		keys[n] = k
		ids[n], _ = signing.KeyID(&k.PublicKey)
	}
	rootDoc := func(app, exp, root string, content []string, contentThreshold int, deploy string) signing.Root {
		r := signing.Root{Schema: 1, Version: 1, AppID: app, ExpiresAt: exp, Keys: map[string]signing.RootKey{}}
		for _, n := range append([]string{root, deploy}, content...) {
			pk, _ := signing.PublicKeyBase64(&keys[n].PublicKey)
			r.Keys[ids[n]] = signing.RootKey{Alg: signing.Alg, PublicKey: pk}
		}
		var contentIDs []string
		for _, n := range content {
			contentIDs = append(contentIDs, ids[n])
		}
		r.Roles = signing.Roles{Root: signing.Role{KeyIDs: []string{ids[root]}, Threshold: 1}, Content: signing.Role{KeyIDs: contentIDs, Threshold: contentThreshold},
			Deployment: signing.DeploymentRole{KeyIDs: []string{ids[deploy]}, Threshold: 1, Channels: []string{"production", "staging"}}}
		return r
	}
	signed := func(typ string, payload []byte, signers ...string) *signing.Envelope {
		e := signing.NewEnvelope(typ, payload)
		for _, n := range signers {
			if err := e.Sign(keys[n]); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	rootEnv := func(r signing.Root, signers ...string) *signing.Envelope {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return signed(signing.RootType, b, signers...)
	}
	trustedA := rootEnv(rootDoc(dAppA, dExpires, "rootA", []string{"contentA"}, 1, "deployA"), "rootA")
	trustedB := rootEnv(rootDoc(dAppB, dExpires, "rootB", []string{"contentB"}, 1, "deployB"), "rootB")
	trustedA2of2 := rootEnv(rootDoc(dAppA, dExpires, "rootA", []string{"contentA", "contentA2"}, 2, "deployA"), "rootA")

	logo := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR test image")
	strs := []byte(`{"greeting":"hello"}`)
	res := func(path, typ string, data []byte) signing.Resource {
		return signing.Resource{Artifact: signing.Artifact{Path: path, SHA256: sha256Hex(data), SizeBytes: int64(len(data))}, ContentType: typ}
	}
	manifest := signing.DataManifest{DataVersion: 1, AppID: dAppA, Platform: "android", RevisionID: revision, Schema: schemaMain2,
		Config: map[string]signing.TypedValue{
			"enabled":        {Type: "bool", Value: jsontext.Value(`true`)},
			"home.title":     {Type: "string", Value: jsontext.Value(`"Welcome"`)},
			"maxItems":       {Type: "int", Value: jsontext.Value(`-9223372036854775808`)},
			"ratio":          {Type: "double", Value: jsontext.Value(`0.25`)},
			"theme":          {Type: "json", Value: jsontext.Value(`{"accent":"#0a84ff","sizes":[12,14]}`)},
			"support_email":  {Type: "string", Value: jsontext.Value(`"help@example.com"`)},
			"retry.backoffS": {Type: "int", Value: jsontext.Value(`30`)},
		},
		Flags:     vectorFlags(),
		Resources: []signing.Resource{res("img/logo.png", "image/png", logo), res("strings/en.json", "application/json", strs)},
		CreatedAt: "2027-05-01T00:00:00Z"}
	good, err := signing.BuildDataManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString
	data := func(payload []byte, signers ...string) *signing.Envelope {
		return signed(signing.DataType, payload, signers...)
	}
	edit := func(from, to string) []byte {
		if !strings.Contains(string(good), from) {
			t.Fatalf("manifest has no %q", from)
		}
		return []byte(strings.Replace(string(good), from, to, 1))
	}
	// raw builds a manifest that skips the checks, for the parse layer.
	raw := func(change func(*signing.DataManifest)) []byte {
		m, _ := signing.ParseDataManifest(good)
		change(m)
		b, err := json.Marshal(m, json.Deterministic(true), json.FormatNilSliceAsNull(true))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := signing.ParseDataManifest(b); err == nil {
			t.Fatalf("raw manifest is valid: %s", b)
		}
		return b
	}
	tampered := func(e *signing.Envelope) *signing.Envelope {
		p, _ := e.PayloadBytes()
		p[len(p)/2] ^= 1
		e.Payload = b64(p)
		return e
	}
	badSig := data(good, "contentA")
	sig, _ := base64.StdEncoding.DecodeString(badSig.Signatures[0].Sig)
	sig[len(sig)-1] ^= 1
	badSig.Signatures[0].Sig = b64(sig)
	wrongApp := manifest
	wrongApp.AppID = dAppB
	wrongAppBytes, err := signing.BuildDataManifest(wrongApp)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"img/logo.png": b64(logo), "strings/en.json": b64(strs)}
	altered := append([]byte{}, strs...)
	altered[3] ^= 1
	targetA := &dataTarget{AppID: dAppA, Platform: "android", Schema: schemaMain2}
	tg := func(platform, name string, major int) *dataTarget {
		return &dataTarget{AppID: dAppA, Platform: platform, Schema: signing.SchemaRef{Name: name, Major: major}}
	}
	v1Content := []byte(`{"manifestVersion":1}`)
	dv := func(name, layer, expect string, doc *signing.Envelope) dataVector {
		return dataVector{Name: name, Layer: layer, Kind: "data", TrustedRoot: trustedA, Document: doc, Now: dNowOK, Expect: expect}
	}
	with := func(v dataVector, change func(*dataVector)) dataVector { change(&v); return v }
	bigInt := func(m *signing.DataManifest) {
		m.Config["maxItems"] = signing.TypedValue{Type: "int", Value: jsontext.Value(`9223372036854775808`)}
	}

	f := dataVectorFile{
		Description: "Data protocol v1 test vectors (ADR-0027, docs/spec/data-protocol-v1.md). Test keys only; never use them for real signing. " +
			"Each vector: parse document as an envelope (data: 1 MiB, datadeploy: 16 KiB), parse trustedRoot, then verify document against it at now. " +
			"kind data: signing.VerifyData, then check target (app, platform, schema) when given and each listed resource's bytes. " +
			"kind datadeploy: signing.VerifyDataDeployment, then check target (app, platform, schema, channel), storedGeneration and contentPayload. " +
			"expect is ok or the failure class. flags: verify document against trustedRoot at now, then evaluate each case's flag in its context; " +
			"expect is the variant name, bucket (when given) is the installation's bucket for that flag.",
		Keys: ids,
		Vectors: []dataVector{
			with(dv("data valid", "crypto", "ok", data(good, "contentA")), func(v *dataVector) { v.Target, v.Resources = targetA, files }),
			dv("data one payload byte altered", "crypto", "signature", tampered(data(good, "contentA"))),
			dv("data signature bit flipped", "crypto", "signature", badSig),
			dv("data signed by the deployment key", "crypto", "threshold", data(good, "deployA")),
			dv("data signed by the root key", "crypto", "threshold", data(good, "rootA")),
			dv("data signed by another tenant's content key", "crypto", "threshold", data(good, "contentB")),
			with(dv("data verified against another tenant's root", "crypto", "threshold", data(good, "contentA")), func(v *dataVector) { v.TrustedRoot = trustedB }),
			with(dv("data with one of two required content keys", "crypto", "threshold", data(good, "contentA")), func(v *dataVector) { v.TrustedRoot = trustedA2of2 }),
			with(dv("data with both required content keys", "crypto", "ok", data(good, "contentA", "contentA2")), func(v *dataVector) { v.TrustedRoot = trustedA2of2 }),
			dv("data extra signature by an unlisted key is ignored", "crypto", "ok", data(good, "contentA", "contentB")),
			dv("data with content payload type", "crypto", "payload_type", signed(signing.ContentType, good, "contentA")),
			dv("data with datadeploy payload type", "crypto", "payload_type", signed(signing.DataDeployType, good, "contentA")),
			dv("update content manifest presented as data", "crypto", "payload_type", signed(signing.ContentType, v1Content, "contentA")),
			with(dv("data after the root expired", "crypto", "expired", data(good, "contentA")), func(v *dataVector) { v.Now = dNowLate }),
			dv("data for another app signed by this app's key", "crypto", "app", data(wrongAppBytes, "contentA")),
			with(dv("data for another schema major", "crypto", "target", data(good, "contentA")), func(v *dataVector) { v.Target = tg("android", "main", 3) }),
			with(dv("data for another schema name", "crypto", "target", data(good, "contentA")), func(v *dataVector) { v.Target = tg("android", "store", 2) }),
			with(dv("data for another platform", "crypto", "target", data(good, "contentA")), func(v *dataVector) { v.Target = tg("ios", "main", 2) }),
			with(dv("downloaded resource with one byte altered", "crypto", "digest", data(good, "contentA")), func(v *dataVector) {
				v.Target, v.Resources = targetA, map[string]string{"img/logo.png": b64(logo), "strings/en.json": b64(altered)}
			}),
			with(dv("downloaded resource with an extra byte", "crypto", "digest", data(good, "contentA")), func(v *dataVector) {
				v.Target, v.Resources = targetA, map[string]string{"img/logo.png": b64(append(append([]byte{}, logo...), 0))}
			}),

			dv("data duplicate JSON key", "parse", "parse", data(edit(`"revisionId":`, `"appId":"`+dAppA+`","revisionId":`), "contentA")),
			dv("data duplicate JSON key inside a json value", "parse", "parse", data(edit(`{"accent":`, `{"sizes":[1],"accent":`), "contentA")),
			dv("data unknown field", "parse", "parse", data(edit(`"createdAt":`, `"exec":"sh","createdAt":`), "contentA")),
			dv("data unknown field in a rule", "parse", "parse", data(edit(`"conditions":`, `"script":"x","conditions":`), "contentA")),
			dv("data trailing data", "parse", "parse", data(append(append([]byte{}, good...), []byte(` {}`)...), "contentA")),
			dv("data version 2", "parse", "parse", data(edit(`"dataVersion":1`, `"dataVersion":2`), "contentA")),
			dv("data null resources", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Resources = nil }), "contentA")),
			dv("data schema major zero", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Schema.Major = 0 }), "contentA")),
			dv("data schema name with capitals", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Schema.Name = "Main" }), "contentA")),
			dv("data resource path traversal", "parse", "path", data(edit(`"strings/en.json"`, `"../en.json"`), "contentA")),
			dv("data resource absolute path", "parse", "path", data(edit(`"strings/en.json"`, `"/strings/en.json"`), "contentA")),
			dv("data resource with .js extension", "parse", "path", data(edit(`"strings/en.json"`, `"strings/en.js"`), "contentA")),
			dv("data resource with .DEX extension as an image", "parse", "path", data(edit(`"img/logo.png"`, `"img/logo.DEX"`), "contentA")),
			dv("data resource with .wasm extension", "parse", "path", data(edit(`"strings/en.json"`, `"strings/en.wasm"`), "contentA")),
			dv("data resource paths equal ignoring case", "parse", "path", data(raw(func(m *signing.DataManifest) {
				m.Resources[0].Path, m.Resources[1].Path = "img/Logo.png", "img/logo.png"
			}), "contentA")),
			dv("data resource content type text/html", "parse", "parse", data(edit(`"image/png"`, `"text/html"`), "contentA")),
			dv("data resource content type application/javascript", "parse", "parse", data(edit(`"application/json"`, `"application/javascript"`), "contentA")),
			dv("data resources unsorted", "parse", "parse", data(edit(`"img/logo.png"`, `"x/logo.png"`), "contentA")),
			dv("data resource over 10 MiB", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Resources[0].SizeBytes = signing.MaxResourceBytes + 1 }), "contentA")),
			dv("data resources over 50 MiB in total", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				for i := range 6 {
					m.Resources = append(m.Resources, signing.Resource{Artifact: signing.Artifact{Path: "z/" + strconv.Itoa(i) + ".png", SHA256: strings.Repeat("a", 64), SizeBytes: signing.MaxResourceBytes}, ContentType: "image/png"})
				}
			}), "contentA")),
			dv("data flags unsorted", "parse", "parse", data(edit(`"key":"banner"`, `"key":"zbanner"`), "contentA")),
			dv("data flag with 21 rules", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				for len(m.Flags[1].Rules) <= signing.MaxRules {
					m.Flags[1].Rules = append(m.Flags[1].Rules, signing.Rule{Conditions: []signing.Condition{}, Variant: ptr("off")})
				}
			}), "contentA")),
			dv("data rule with 11 conditions", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				for len(m.Flags[1].Rules[0].Conditions) <= signing.MaxConditions {
					m.Flags[1].Rules[0].Conditions = append(m.Flags[1].Rules[0].Conditions, cond("platform", "eq", "ios"))
				}
			}), "contentA")),
			dv("data appVersion with four parts", "parse", "parse", data(edit(`"2.0.0"`, `"1.2.3.4"`), "contentA")),
			dv("data appVersion with prerelease", "parse", "parse", data(edit(`"2.0.0"`, `"2.0.0-beta.1"`), "contentA")),
			dv("data appVersion with leading zero", "parse", "parse", data(edit(`"2.0.0"`, `"02.0.0"`), "contentA")),
			dv("data appVersion with eq", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[1].Rules[2].Conditions[0].Op = "eq" }), "contentA")),
			dv("data unknown condition field", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[1].Rules[0].Conditions[0].Field = "country" }), "contentA")),
			dv("data attribute condition without a name", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[1].Rules[1].Conditions[0].Name = nil }), "contentA")),
			dv("data platform condition with a name", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[0].Rules[0].Conditions[0].Name = ptr("os") }), "contentA")),
			dv("data split summing to 9999", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[0].Rules[0].Split[1].BasisPoints = 7498 }), "contentA")),
			dv("data rule with split and variant", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[0].Rules[0].Variant = ptr("a") }), "contentA")),
			dv("data rule with empty split", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[0].Rules[0].Split = []signing.Split{} }), "contentA")),
			dv("data rule naming an unknown variant", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[1].Rules[0].Variant = ptr("gone") }), "contentA")),
			dv("data default naming an unknown variant", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[1].Default = "gone" }), "contentA")),
			dv("data flag variants of mixed types", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				m.Flags[2].Variants["mid"] = signing.TypedValue{Type: "string", Value: jsontext.Value(`"50"`)}
			}), "contentA")),
			dv("data flag seed too short", "parse", "parse", data(raw(func(m *signing.DataManifest) { m.Flags[0].Seed = "short" }), "contentA")),
			dv("data int above int64", "parse", "parse", data(raw(bigInt), "contentA")),
			dv("data int with a fraction", "parse", "parse", data(edit(`"value":30`, `"value":30.0`), "contentA")),
			dv("data int with an exponent", "parse", "parse", data(edit(`"value":30`, `"value":3e1`), "contentA")),
			dv("data double that overflows", "parse", "parse", data(edit(`"value":0.25`, `"value":1e400`), "contentA")),
			dv("data bool given as a string", "parse", "parse", data(edit(`"value":true`, `"value":"true"`), "contentA")),
			dv("data string over 4096 bytes", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				m.Config["home.title"] = signing.TypedValue{Type: "string", Value: jsontext.Value(`"` + strings.Repeat("é", 2049) + `"`)}
			}), "contentA")),
			dv("data json value over 64 KiB", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				m.Config["theme"] = signing.TypedValue{Type: "json", Value: jsontext.Value(`"` + strings.Repeat("a", signing.MaxJSONValue-1) + `"`)}
			}), "contentA")),
			dv("data json value nested 33 deep", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				m.Config["theme"] = signing.TypedValue{Type: "json", Value: jsontext.Value(strings.Repeat("[", 33) + strings.Repeat("]", 33))}
			}), "contentA")),
			dv("data unknown value type", "parse", "parse", data(edit(`"type":"double"`, `"type":"float"`), "contentA")),
			dv("data config key starting with a digit", "parse", "parse", data(raw(func(m *signing.DataManifest) {
				m.Config["1st"] = signing.TypedValue{Type: "bool", Value: jsontext.Value(`true`)}
			}), "contentA")),
			dv("data with five signatures", "parse", "parse", data(good, "contentA", "contentA2", "rootA", "deployA", "contentB")),
		},
	}

	dep := signing.DataDeployment{DeploymentVersion: 1, DeploymentID: "0190a000-0000-7000-8000-000000000501", AppID: dAppA, Platform: "android",
		Schema: schemaMain2, Channel: "production", Generation: 5, Action: signing.ActionActivate, RevisionID: revision, ContentDigest: sha256Hex(good),
		RolloutBasisPoints: 2500, RolloutSeed: "seed-0190a000-0501", NotBefore: "2027-05-01T00:00:00Z", ExpiresAt: "2027-08-01T00:00:00Z",
		PolicyVersion: 1, ApprovalDigest: strings.Repeat("d", 64)}
	depEnv := func(change func(*signing.DataDeployment), signers ...string) *signing.Envelope {
		d := dep
		if change != nil {
			change(&d)
		}
		b, err := signing.BuildDataDeployment(d)
		if err != nil {
			t.Fatal(err)
		}
		return signed(signing.DataDeployType, b, signers...)
	}
	rawDep := func(from, to string) *signing.Envelope {
		b, _ := signing.BuildDataDeployment(dep)
		if !strings.Contains(string(b), from) {
			t.Fatalf("deployment has no %q", from)
		}
		return signed(signing.DataDeployType, []byte(strings.Replace(string(b), from, to, 1)), "deployA")
	}
	prod := &dataTarget{AppID: dAppA, Platform: "android", Schema: schemaMain2, Channel: "production"}
	other := func(change func(*dataTarget)) *dataTarget { c := *prod; change(&c); return &c }
	goodB64 := b64(good)
	v1Dep := []byte(`{"deploymentVersion":1}`)
	ddv := func(name, layer, expect string, env *signing.Envelope, tgt *dataTarget, stored int64, content, now string) dataVector {
		return dataVector{Name: name, Layer: layer, Kind: "datadeploy", TrustedRoot: trustedA, Document: env, Now: now, Target: tgt,
			StoredGeneration: stored, ContentPayload: content, Expect: expect}
	}
	f.Vectors = append(f.Vectors,
		ddv("datadeploy valid", "crypto", "ok", depEnv(nil, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy withdraw valid", "crypto", "ok", depEnv(func(d *signing.DataDeployment) { d.Action, d.RolloutBasisPoints = signing.ActionWithdraw, 10000 }, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy one payload byte altered", "crypto", "signature", tampered(depEnv(nil, "deployA")), prod, 4, goodB64, dNowOK),
		ddv("datadeploy signed by the content key", "crypto", "threshold", depEnv(nil, "contentA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy signed by another tenant's deployment key", "crypto", "threshold", depEnv(nil, "deployB"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy with deployment payload type", "crypto", "payload_type", signed(signing.DeploymentType, mustBuildDataDeployment(t, dep), "deployA"), prod, 4, goodB64, dNowOK),
		ddv("update deployment presented as datadeploy", "crypto", "payload_type", signed(signing.DeploymentType, v1Dep, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy on a channel the root does not delegate", "crypto", "scope", depEnv(func(d *signing.DataDeployment) { d.Channel = "beta" }, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy for another app", "crypto", "app", depEnv(func(d *signing.DataDeployment) { d.AppID = dAppB }, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy expired", "crypto", "expired", depEnv(nil, "deployA"), prod, 4, goodB64, "2027-09-01T00:00:00Z"),
		ddv("datadeploy after the root expired", "crypto", "expired", depEnv(func(d *signing.DataDeployment) {
			d.NotBefore, d.ExpiresAt = "2028-05-01T00:00:00Z", "2028-08-01T00:00:00Z"
		}, "deployA"), prod, 4, goodB64, dNowLate),
		ddv("datadeploy not yet valid", "crypto", "expired", depEnv(func(d *signing.DataDeployment) { d.NotBefore = "2027-07-01T00:00:00Z" }, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy within clock skew of notBefore", "crypto", "ok", depEnv(func(d *signing.DataDeployment) { d.NotBefore = "2027-06-01T00:04:00Z" }, "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy replayed at the stored generation", "crypto", "generation", depEnv(nil, "deployA"), prod, 5, goodB64, dNowOK),
		ddv("datadeploy older than the stored generation", "crypto", "generation", depEnv(nil, "deployA"), prod, 9, goodB64, dNowOK),
		ddv("datadeploy for another schema major", "crypto", "target", depEnv(nil, "deployA"), other(func(c *dataTarget) { c.Schema.Major = 3 }), 4, goodB64, dNowOK),
		ddv("datadeploy for another schema name", "crypto", "target", depEnv(nil, "deployA"), other(func(c *dataTarget) { c.Schema.Name = "store" }), 4, goodB64, dNowOK),
		ddv("datadeploy for another channel", "crypto", "target", depEnv(nil, "deployA"), other(func(c *dataTarget) { c.Channel = "staging" }), 4, goodB64, dNowOK),
		ddv("datadeploy for another platform", "crypto", "target", depEnv(nil, "deployA"), other(func(c *dataTarget) { c.Platform = "ios" }), 4, goodB64, dNowOK),
		ddv("datadeploy naming other data", "crypto", "digest", depEnv(nil, "deployA"), prod, 4, b64(wrongAppBytes), dNowOK),
		ddv("datadeploy given an update manifest", "crypto", "digest", depEnv(nil, "deployA"), prod, 4, b64(v1Content), dNowOK),
		ddv("datadeploy partial withdrawal", "parse", "parse", signed(signing.DataDeployType, []byte(strings.Replace(strings.Replace(string(mustBuildDataDeployment(t, dep)),
			`"action":"activate"`, `"action":"withdraw"`, 1), `"rolloutBasisPoints":2500`, `"rolloutBasisPoints":5000`, 1)), "deployA"), prod, 4, goodB64, dNowOK),
		ddv("datadeploy generation zero", "parse", "parse", rawDep(`"generation":5`, `"generation":0`), prod, 0, goodB64, dNowOK),
		ddv("datadeploy rollout above 100%", "parse", "parse", rawDep(`"rolloutBasisPoints":2500`, `"rolloutBasisPoints":10001`), prod, 4, goodB64, dNowOK),
		ddv("datadeploy with a runtimeId", "parse", "parse", rawDep(`"channel":`, `"runtimeId":"0190a000-0000-7000-8000-000000000101","channel":`), prod, 4, goodB64, dNowOK),
		ddv("datadeploy schema major zero", "parse", "parse", rawDep(`"major":2`, `"major":0`), prod, 4, goodB64, dNowOK),
		ddv("datadeploy duplicate JSON key", "parse", "parse", rawDep(`"channel":`, `"channel":"staging","channel":`), prod, 4, goodB64, dNowOK),
	)

	ctx := func(platform, channel, version, installation string, attrs map[string]string) flags.Context {
		if attrs == nil {
			attrs = map[string]string{}
		}
		return flags.Context{AppID: dAppA, Platform: platform, Channel: channel, AppVersion: version, InstallationID: installation, Attributes: attrs}
	}
	tier := func(v string) map[string]string { return map[string]string{"tier": v} }
	f.Flags = flagVectors{TrustedRoot: trustedA, Document: data(good, "contentA"), Now: dNowOK, Cases: []flagCase{
		{Name: "no rule matches: default", Flag: "checkout.v2", Context: ctx("ios", "production", "1.0.0", "i-1", nil), Expect: "off"},
		{Name: "first matching rule wins", Flag: "checkout.v2", Context: ctx("ios", "beta", "2.5.0", "i-1", tier("gold")), Expect: "beta"},
		{Name: "all conditions match", Flag: "checkout.v2", Context: ctx("ios", "production", "1.0.0", "i-1", tier("platinum")), Expect: "gold"},
		{Name: "one condition fails", Flag: "checkout.v2", Context: ctx("android", "production", "1.0.0", "i-1", tier("gold")), Expect: "off"},
		{Name: "missing attribute is false", Flag: "checkout.v2", Context: ctx("ios", "production", "1.0.0", "i-1", map[string]string{"plan": "gold"}), Expect: "off"},
		{Name: "attribute compared exactly", Flag: "checkout.v2", Context: ctx("ios", "production", "1.0.0", "i-1", tier("Gold")), Expect: "off"},
		{Name: "later rule after earlier rules miss", Flag: "checkout.v2", Context: ctx("ios", "production", "2.0.0", "i-1", tier("silver")), Expect: "new"},
		{Name: "version at gte bound", Flag: "checkout.v2", Context: ctx("android", "production", "2.0.0", "i-1", nil), Expect: "new"},
		{Name: "version just below gte bound", Flag: "checkout.v2", Context: ctx("android", "production", "1.999999999.999999999", "i-1", nil), Expect: "off"},
		{Name: "version just below lt bound", Flag: "checkout.v2", Context: ctx("android", "production", "2.999.999", "i-1", nil), Expect: "new"},
		{Name: "version at lt bound", Flag: "checkout.v2", Context: ctx("android", "production", "3.0.0", "i-1", nil), Expect: "off"},
		{Name: "versions compare as numbers", Flag: "checkout.v2", Context: ctx("android", "production", "2.10.0", "i-1", nil), Expect: "new"},
		{Name: "prerelease app version never matches", Flag: "checkout.v2", Context: ctx("android", "production", "2.1.0-beta", "i-1", nil), Expect: "off"},
		{Name: "two-part app version matches", Flag: "checkout.v2", Context: ctx("android", "production", "2.1", "i-1", nil), Expect: "new"},
		{Name: "one-part app version equals x.0.0", Flag: "checkout.v2", Context: ctx("android", "production", "2", "i-1", nil), Expect: "new"},
		{Name: "app version 1.2.0 equals manifest 1.2", Flag: "min_version", Context: ctx("android", "production", "1.2.0", "i-1", nil), Expect: "mid"},
		{Name: "app version 1.2 equals manifest 1.2", Flag: "min_version", Context: ctx("android", "production", "1.2", "i-1", nil), Expect: "mid"},
		{Name: "app version 1.1.9 below manifest 1.2", Flag: "min_version", Context: ctx("android", "production", "1.1.9", "i-1", nil), Expect: "old"},
		{Name: "app version 1 below manifest 1.2", Flag: "min_version", Context: ctx("android", "production", "1", "i-1", nil), Expect: "old"},
		{Name: "app version 7 below gte 7.0.1", Flag: "min_version", Context: ctx("android", "production", "7", "i-1", nil), Expect: "mid"},
		{Name: "app version 7.0.1 at gte 7.0.1", Flag: "min_version", Context: ctx("android", "production", "7.0.1", "i-1", nil), Expect: "v7"},
		{Name: "four-part app version matches no version condition", Flag: "min_version", Context: ctx("android", "production", "1.2.3.4", "i-1", nil), Expect: "mid"},
		{Name: "empty app version never matches", Flag: "checkout.v2", Context: ctx("android", "production", "", "i-1", nil), Expect: "off"},
		{Name: "split rule skipped when its condition fails", Flag: "banner", Context: ctx("ios", "production", "1.0.0", "i-1", nil), Expect: "off"},
		{Name: "in condition matches", Flag: "list_limit", Context: ctx("android", "staging", "1.0.0", "i-1", nil), Expect: "high"},
	}}
	for _, s := range []struct {
		key    string
		bucket int
		expect string
	}{
		{"banner", 0, "a"}, {"banner", 2499, "a"}, {"banner", 2500, "b"}, {"banner", 9998, "b"}, {"banner", 9999, "c"},
		{"list_limit", 0, "low"}, {"list_limit", 4999, "low"}, {"list_limit", 5000, "mid"}, {"list_limit", 9999, "mid"},
	} {
		seed := ""
		for _, fl := range vectorFlags() {
			if fl.Key == s.key {
				seed = fl.Seed
			}
		}
		id := installationInBucket(t, s.key, seed, s.bucket)
		f.Flags.Cases = append(f.Flags.Cases, flagCase{Name: s.key + " split at bucket " + strconv.Itoa(s.bucket), Flag: s.key,
			Context: ctx("android", "production", "1.0.0", id, nil), Bucket: ptr(s.bucket), Expect: s.expect})
	}

	out, err := json.Marshal(f, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataVectorsFile, append(out, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustBuildDataDeployment(t *testing.T, d signing.DataDeployment) []byte {
	t.Helper()
	b, err := signing.BuildDataDeployment(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// installationInBucket finds an installation ID whose bucket for the flag is exactly bucket.
func installationInBucket(t *testing.T, key, seed string, bucket int) string {
	t.Helper()
	for i := range 1_000_000 {
		if id := "install-" + strconv.Itoa(i); flags.Bucket(dAppA, key, seed, id) == bucket {
			return id
		}
	}
	t.Fatalf("no installation in bucket %d", bucket)
	return ""
}
