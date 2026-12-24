package signing

import (
	"os"
	"testing"
)

// FuzzParsers feeds arbitrary bytes to every parser: none may panic, and every
// error must carry a failure class.
func FuzzParsers(f *testing.F) {
	if raw, err := os.ReadFile(vectorsFile); err == nil {
		f.Add(raw)
	}
	f.Add([]byte(`{"payloadType":"x","payload":"e30=","signatures":[{"keyid":"` + "00000000000000000000000000000000000000000000000000000000000000ab" + `","sig":"AA=="}]}`))
	f.Add([]byte(`{"manifestVersion":1,"artifacts":[{"path":"../a"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := ParseEnvelope(data, MaxContentEnvelope); err != nil && Code(err) == "unknown" {
			t.Fatalf("unclassified envelope error: %v", err)
		}
		if _, err := ParseRoot(data); err != nil && Code(err) == "unknown" {
			t.Fatalf("unclassified root error: %v", err)
		}
		if _, err := ParseManifest(data); err != nil && Code(err) == "unknown" {
			t.Fatalf("unclassified manifest error: %v", err)
		}
	})
}
