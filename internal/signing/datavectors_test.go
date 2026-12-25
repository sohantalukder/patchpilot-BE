package signing_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"flag"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/sohantalukder/patchpilot/internal/flags"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// The data vectors are shared with the Kotlin and Swift SDKs (P10 slices 4 and 5).
// Regenerate with: go test ./internal/signing -run TestDataVectors -update-data-vectors
const dataVectorsFile = "../../docs/spec/vectors/data-protocol-v1.json"

var updateDataVectors = flag.Bool("update-data-vectors", false, "regenerate "+dataVectorsFile)

type dataVectorFile struct {
	Description string            `json:"description"`
	Keys        map[string]string `json:"keys"` // name -> key ID, for readers
	Vectors     []dataVector      `json:"vectors"`
	Flags       flagVectors       `json:"flags"`
}

type dataVector struct {
	Name        string            `json:"name"`
	Layer       string            `json:"layer"`
	Kind        string            `json:"kind"` // data or datadeploy
	TrustedRoot *signing.Envelope `json:"trustedRoot"`
	Document    *signing.Envelope `json:"document"`
	Now         string            `json:"now"`
	Target      *dataTarget       `json:"target,omitzero"`
	// Data vectors: path -> base64 bytes the device downloaded.
	Resources map[string]string `json:"resources,omitzero"`
	// Datadeploy vectors: the device's highest accepted generation for the
	// data target and the data manifest payload (base64) it was given.
	StoredGeneration int64  `json:"storedGeneration,omitzero"`
	ContentPayload   string `json:"contentPayload,omitzero"`
	Expect           string `json:"expect"`
}

type dataTarget struct {
	AppID    string            `json:"appId"`
	Platform string            `json:"platform"`
	Schema   signing.SchemaRef `json:"schema"`
	Channel  string            `json:"channel,omitzero"`
}

// flagVectors: verify document against trustedRoot at now, then evaluate
// each case's flag (by key) in its context.
type flagVectors struct {
	TrustedRoot *signing.Envelope `json:"trustedRoot"`
	Document    *signing.Envelope `json:"document"`
	Now         string            `json:"now"`
	Cases       []flagCase        `json:"cases"`
}

type flagCase struct {
	Name    string        `json:"name"`
	Flag    string        `json:"flag"`
	Context flags.Context `json:"context"`
	// Bucket is the installation's bucket for the flag, given for split cases.
	Bucket *int   `json:"bucket,omitzero"`
	Expect string `json:"expect"`
}

const (
	dAppA    = "0190a000-0000-7000-8000-00000000000a"
	dAppB    = "0190a000-0000-7000-8000-00000000000b"
	revision = "0190a000-0000-7000-8000-000000000401"
	dNowOK   = "2027-06-01T00:00:00Z"
	dNowLate = "2028-06-01T00:00:00Z"
	dExpires = "2028-01-01T00:00:00Z"
)

var schemaMain2 = signing.SchemaRef{Name: "main", Major: 2}

func TestDataVectors(t *testing.T) {
	if *updateDataVectors {
		writeDataVectors(t)
	}
	raw, err := os.ReadFile(dataVectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var f dataVectorFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Vectors) < 70 || len(f.Flags.Cases) < 20 {
		t.Fatalf("only %d vectors and %d flag cases", len(f.Vectors), len(f.Flags.Cases))
	}
	for _, v := range f.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			if got := signing.Code(runDataVector(v)); got != v.Expect {
				t.Fatalf("got %s, want %s", got, v.Expect)
			}
		})
	}
	m, err := verifyAt(f.Flags.TrustedRoot, f.Flags.Document, f.Flags.Now)
	if err != nil {
		t.Fatalf("flag manifest: %v", err)
	}
	for _, c := range f.Flags.Cases {
		t.Run("flag "+c.Name, func(t *testing.T) {
			i := slices.IndexFunc(m.Flags, func(fl signing.Flag) bool { return fl.Key == c.Flag })
			if i < 0 {
				t.Fatalf("no flag %s", c.Flag)
			}
			if c.Bucket != nil {
				if got := flags.Bucket(c.Context.AppID, c.Flag, m.Flags[i].Seed, c.Context.InstallationID); got != *c.Bucket {
					t.Fatalf("bucket %d, want %d", got, *c.Bucket)
				}
			}
			if got := flags.Evaluate(m.Flags[i], c.Context); got != c.Expect {
				t.Fatalf("got %s, want %s", got, c.Expect)
			}
		})
	}
}

func verifyAt(rootEnv, doc *signing.Envelope, at string) (*signing.DataManifest, error) {
	now, _ := time.Parse(time.RFC3339, at)
	payload, _ := rootEnv.PayloadBytes()
	root, err := signing.ParseRoot(payload)
	if err != nil {
		return nil, err
	}
	return signing.VerifyData(root, doc, now)
}

// runDataVector is what a device does with a data vector.
func runDataVector(v dataVector) error {
	now, _ := time.Parse(time.RFC3339, v.Now)
	limit := signing.MaxDataEnvelope
	if v.Kind == "datadeploy" {
		limit = signing.MaxDataDeployEnvelope
	}
	b, err := v.Document.Marshal()
	if err != nil {
		return err
	}
	doc, err := signing.ParseEnvelope(b, limit)
	if err != nil {
		return err
	}
	payload, _ := v.TrustedRoot.PayloadBytes()
	root, err := signing.ParseRoot(payload)
	if err != nil {
		return err
	}
	if v.Kind == "datadeploy" {
		d, err := signing.VerifyDataDeployment(root, doc, now)
		if err != nil {
			return err
		}
		data, _ := base64.StdEncoding.DecodeString(v.ContentPayload)
		return d.CheckDevice(v.Target.AppID, v.Target.Platform, v.Target.Schema, v.Target.Channel, v.StoredGeneration, data)
	}
	m, err := signing.VerifyData(root, doc, now)
	if err != nil {
		return err
	}
	if v.Target != nil {
		if err := m.CheckTarget(v.Target.AppID, v.Target.Platform, v.Target.Schema); err != nil {
			return err
		}
	}
	for _, r := range m.Resources {
		if b64, ok := v.Resources[r.Path]; ok {
			data, _ := base64.StdEncoding.DecodeString(b64)
			if err := r.CheckBytes(data); err != nil {
				return err
			}
		}
	}
	return nil
}
