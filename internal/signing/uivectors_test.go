package signing_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// The ui-v1 vectors are shared with the Kotlin and Swift SDKs (ADR-0035). They hold no keys or signatures, so
// regenerating changes only what the list below changes:
// go test ./internal/signing -run TestScreenVectors -update-ui-vectors
const uiVectorsFile = "../../docs/spec/vectors/ui-v1.json"

var updateUIVectors = flag.Bool("update-ui-vectors", false, "regenerate "+uiVectorsFile)

type uiVectorFile struct {
	Description      string     `json:"description"`
	SupportedCatalog int        `json:"supportedCatalog"`
	Vectors          []uiVector `json:"vectors"`
}

// uiVector: parse document (exact UTF-8 text) for a device that renders supportedCatalog; when that passes,
// resolve it against the revision's config values and resource content types. Expect is the first failure
// class, or ok.
type uiVector struct {
	Name      string                        `json:"name"`
	Document  string                        `json:"document"`
	Config    map[string]signing.TypedValue `json:"config"`
	Resources map[string]string             `json:"resources"`
	Expect    string                        `json:"expect"`
}

const okScreen = `{"ui":1,"screen":"home","catalog":1,"root":{"type":"column","props":{"gap":12,"padding":16},"children":[` +
	`{"type":"text","props":{"value":"Weekend menu","style":"title"}},` +
	`{"type":"text","props":{"value":{"$config":"promo.subtitle"},"tone":"muted"}},` +
	`{"type":"image","props":{"src":"images/brunch.png","alt":"A brunch table","width":16,"height":9}},` +
	`{"type":"row","props":{"align":"center"},"children":[{"type":"button","props":{"label":"Order now","style":"primary"},"action":{"navigate":"/menu/brunch"}},` +
	`{"type":"button","props":{"label":"Terms","style":"plain"},"action":{"openUrl":"promo.terms_url"}}]},` +
	`{"type":"divider"},{"type":"spacer","props":{"size":8}},` +
	`{"type":"card","props":{"padding":12},"action":{"call":"addToCart","args":{"sku":"brunch-box","qty":1,"gift":false}},"children":[{"type":"text","props":{"value":"Brunch box"}}]},` +
	`{"type":"list","props":{"gap":4},"children":[{"type":"custom","props":{"name":"loyaltyBadge","args":{"tier":"gold"}}}]},` +
	`{"type":"stack","children":[]}]}}`

func okConfig() map[string]signing.TypedValue {
	return map[string]signing.TypedValue{
		"promo.subtitle":  {Type: "string", Value: jsontext.Value(`"Free delivery on orders over $20"`)},
		"promo.terms_url": {Type: "string", Value: jsontext.Value(`"https://example.com/terms"`)},
		"promo.count":     {Type: "int", Value: jsontext.Value(`3`)},
		"promo.http_url":  {Type: "string", Value: jsontext.Value(`"http://example.com/terms"`)},
	}
}

func okResources() map[string]string {
	return map[string]string{"images/brunch.png": "image/png", "ui/home.json": "application/json", "notes.txt": "text/plain"}
}

// screen wraps a root node in an otherwise valid document.
func screen(root string) string { return `{"ui":1,"screen":"home","catalog":1,"root":` + root + `}` }

func nested(depth int) string {
	return strings.Repeat(`{"type":"column","children":[`, depth-1) + `{"type":"divider"}` + strings.Repeat(`]}`, depth-1)
}

func siblings(n int) string {
	items := make([]string, n)
	for i := range items {
		items[i] = `{"type":"divider"}`
	}
	return `{"type":"column","children":[` + strings.Join(items, ",") + `]}`
}

func buildUIVectors() []uiVector {
	v := func(name, doc, expect string) uiVector {
		return uiVector{Name: name, Document: doc, Config: okConfig(), Resources: okResources(), Expect: expect}
	}
	tenColumns := `{"type":"column","children":[` + strings.TrimSuffix(strings.Repeat(siblings(199)+",", 10), ",") + `]}`
	return []uiVector{
		v("a screen using every catalog 1 component", okScreen, "ok"),
		v("the smallest screen", screen(`{"type":"divider"}`), "ok"),
		v("strings at the size limit", screen(`{"type":"text","props":{"value":"`+strings.Repeat("a", signing.MaxScreenString)+`"}}`), "ok"),
		v("nesting at the depth limit", screen(nested(signing.MaxScreenDepth)), "ok"),
		v("a container at the children limit", screen(siblings(signing.MaxChildren)), "ok"),
		v("null members count as absent", screen(`{"type":"column","props":{"gap":null,"align":null},"action":null,"children":[{"type":"text","props":{"value":"Hi","style":null}},{"type":"divider","children":null}]}`), "ok"),
		v("a negative zero gap", screen(`{"type":"column","props":{"gap":-0},"children":[]}`), "ok"),

		v("not JSON", `{"ui":1,`, "parse"),
		v("trailing data", screen(`{"type":"divider"}`)+` {}`, "parse"),
		v("a duplicate member", `{"ui":1,"ui":1,"screen":"home","catalog":1,"root":{"type":"divider"}}`, "parse"),
		v("an unknown top-level member", `{"ui":1,"screen":"home","catalog":1,"root":{"type":"divider"},"script":"x"}`, "parse"),
		v("an unknown node member", screen(`{"type":"divider","onTap":"x"}`), "parse"),
		v("an unknown prop", screen(`{"type":"text","props":{"value":"Hi","html":"<b>Hi</b>"}}`), "parse"),
		v("ui format 2", `{"ui":2,"screen":"home","catalog":1,"root":{"type":"divider"}}`, "parse"),
		v("a bad screen id", `{"ui":1,"screen":"Home Screen","catalog":1,"root":{"type":"divider"}}`, "parse"),
		v("catalog 0", `{"ui":1,"screen":"home","catalog":0,"root":{"type":"divider"}}`, "parse"),
		v("text without a value", screen(`{"type":"text","props":{"style":"title"}}`), "parse"),
		v("an unknown text style", screen(`{"type":"text","props":{"value":"Hi","style":"blink"}}`), "parse"),
		v("children on a leaf", screen(`{"type":"text","props":{"value":"Hi"},"children":[]}`), "parse"),
		v("a fractional gap", screen(`{"type":"column","props":{"gap":1.5},"children":[]}`), "parse"),
		v("padding over 64", screen(`{"type":"stack","props":{"padding":65},"children":[]}`), "parse"),
		v("width without height", screen(`{"type":"image","props":{"src":"images/brunch.png","alt":"x","width":4}}`), "parse"),
		v("a custom component without a name", screen(`{"type":"custom","props":{}}`), "parse"),
		v("a custom arg that is an object", screen(`{"type":"custom","props":{"name":"badge","args":{"style":{"color":"red"}}}}`), "parse"),

		v("a document over the size limit", screen(`{"type":"text","props":{"value":"`+strings.Repeat("a", signing.MaxScreenBytes)+`"}}`), "limit"),
		v("a string over the size limit", screen(`{"type":"text","props":{"value":"`+strings.Repeat("a", signing.MaxScreenString+1)+`"}}`), "limit"),
		v("nesting past the depth limit", screen(nested(signing.MaxScreenDepth+1)), "limit"),
		v("a container past the children limit", screen(siblings(signing.MaxChildren+1)), "limit"),
		v("more components than the limit", screen(tenColumns), "limit"),
		v("too many custom args", screen(`{"type":"custom","props":{"name":"badge","args":{`+args(signing.MaxCallArgs+1)+`}}}`), "limit"),

		v("an unknown component", screen(`{"type":"webview","props":{"url":"https://example.com"}}`), "component"),
		v("an unknown component deep in the tree", screen(`{"type":"column","children":[{"type":"row","children":[{"type":"video"}]}]}`), "component"),
		v("a newer catalog than the app renders", `{"ui":1,"screen":"home","catalog":2,"root":{"type":"divider"}}`, "component"),

		v("a button without an action", screen(`{"type":"button","props":{"label":"Go"}}`), "action"),
		v("an action on a divider", screen(`{"type":"divider","action":{"navigate":"/home"}}`), "action"),
		v("an empty action", screen(`{"type":"card","action":{},"children":[]}`), "action"),
		v("two actions at once", screen(`{"type":"card","action":{"navigate":"/a","call":"b"},"children":[]}`), "action"),
		v("args on navigate", screen(`{"type":"card","action":{"navigate":"/a","args":{"x":1}},"children":[]}`), "action"),
		v("a route that is a URL", screen(`{"type":"card","action":{"navigate":"https://evil.example/"},"children":[]}`), "action"),
		v("a call with a bad name", screen(`{"type":"card","action":{"call":"rm -rf"},"children":[]}`), "action"),
		v("an integer written with an exponent", screen(`{"type":"column","props":{"gap":1e1},"children":[]}`), "parse"),
		v("a required prop set to null", screen(`{"type":"text","props":{"value":null}}`), "parse"),
		v("props that are not an object", screen(`{"type":"divider","props":[]}`), "parse"),
		v("a malformed node deep in the tree before a bad component", screen(`{"type":"column","children":[{"type":"blink"},{"type":"divider","onTap":1}]}`), "parse"),
		v("nesting far past the depth limit", screen(nested(40)), "limit"),
		v("too many call args", screen(`{"type":"card","action":{"call":"add","args":{`+args(signing.MaxCallArgs+1)+`}},"children":[]}`), "action"),
		v("a call arg that is a float", screen(`{"type":"card","action":{"call":"add","args":{"qty":1.5}},"children":[]}`), "action"),

		v("a binding with a bad key", screen(`{"type":"text","props":{"value":{"$config":"9lives"}}}`), "binding"),
		v("a binding with no key", screen(`{"type":"text","props":{"value":{}}}`), "binding"),
		v("openUrl with a literal URL", screen(`{"type":"card","action":{"openUrl":"https://example.com"},"children":[]}`), "binding"),
		v("a binding to a missing config value", screen(`{"type":"text","props":{"value":{"$config":"promo.missing"}}}`), "binding"),
		v("a text binding to an int", screen(`{"type":"text","props":{"value":{"$config":"promo.count"}}}`), "binding"),
		v("openUrl to an http URL", screen(`{"type":"card","action":{"openUrl":"promo.http_url"},"children":[]}`), "binding"),
		v("openUrl to a value that is not a URL", screen(`{"type":"card","action":{"openUrl":"promo.subtitle"},"children":[]}`), "binding"),

		v("an image src with ..", screen(`{"type":"image","props":{"src":"../secrets.png","alt":"x"}}`), "path"),
		v("an image src that is absolute", screen(`{"type":"image","props":{"src":"/images/brunch.png","alt":"x"}}`), "path"),
		v("an image src pointing at a screen", screen(`{"type":"image","props":{"src":"ui/home.json","alt":"x"}}`), "path"),
		v("an image that is not in the revision", screen(`{"type":"image","props":{"src":"images/missing.png","alt":"x"}}`), "path"),
		v("an image src that is a text resource", screen(`{"type":"image","props":{"src":"notes.txt","alt":"x"}}`), "path"),
	}
}

func args(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`"a%d":%d`, i, i)
	}
	return strings.Join(parts, ",")
}

func runUIVector(v uiVector, catalog int) string {
	s, err := signing.ParseScreen([]byte(v.Document), catalog)
	if err == nil {
		err = s.Resolve(v.Config, v.Resources)
	}
	return signing.Code(err)
}

func TestScreenVectors(t *testing.T) {
	if *updateUIVectors {
		f := uiVectorFile{
			Description:      "ui-v1 screen vectors (docs/spec/ui-v1.md). Parse document for a device that renders catalogs up to supportedCatalog; if that passes, resolve it against config (typed values) and resources (path to content type). expect is the failure class or ok.",
			SupportedCatalog: 1,
			Vectors:          buildUIVectors(),
		}
		b, err := json.Marshal(f, json.Deterministic(true), jsontext.Multiline(true))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(uiVectorsFile, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(uiVectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var f uiVectorFile
	if err := json.Unmarshal(b, &f, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) != len(buildUIVectors()) {
		t.Fatalf("%s is stale: run with -update-ui-vectors", uiVectorsFile)
	}
	for _, v := range f.Vectors {
		if got := runUIVector(v, f.SupportedCatalog); got != v.Expect {
			t.Errorf("%s: got %s, want %s", v.Name, got, v.Expect)
		}
	}
}

func TestScreenParsesWhatItReads(t *testing.T) {
	s, err := signing.ParseScreen([]byte(okScreen), 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "home" || s.Root.Type != "column" || len(s.Root.Children) != 9 {
		t.Fatalf("unexpected screen %+v", s)
	}
	if a := s.Root.Children[6].Action; a == nil || a.Call != "addToCart" || len(a.Args) != 3 {
		t.Fatalf("card action not read: %+v", a)
	}
}

func FuzzParseScreen(f *testing.F) {
	f.Add([]byte(okScreen))
	f.Add([]byte(screen(nested(30))))
	f.Fuzz(func(t *testing.T, doc []byte) {
		s, err := signing.ParseScreen(doc, 1)
		if err == nil {
			_ = s.Resolve(okConfig(), okResources())
		}
	})
}

// TestResolvedJSON checks the resolved form against the fixture the Kotlin and Swift SDKs also produce.
func TestResolvedJSON(t *testing.T) {
	b, err := os.ReadFile(uiVectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var f uiVectorFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	v := f.Vectors[0]
	s, err := signing.ParseScreen([]byte(v.Document), 1)
	if err == nil {
		err = s.Resolve(v.Config, v.Resources)
	}
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ResolvedJSON(v.Config, func(src string) string { return "/files/" + src })
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../docs/spec/vectors/ui-v1-resolved.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.TrimSpace(string(want)) {
		t.Fatalf("resolved form:\n got %s\nwant %s", got, want)
	}
}
