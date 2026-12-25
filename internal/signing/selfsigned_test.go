package signing

import (
	"encoding/json"
	"errors"
	"testing"
)

// An embedded root may be any version, but only its own root keys can vouch for it.
func TestSelfSignedAcceptsLaterVersionsOnlyWithOwnRootKeys(t *testing.T) {
	r, keys := testRoot(t)
	r.Version = 3
	b, _ := json.Marshal(r)
	parsed, err := ParseRoot(b)
	if err != nil {
		t.Fatal(err)
	}
	good := NewEnvelope(RootType, b)
	_ = good.Sign(keys["root"])
	if err := SelfSigned(parsed, good); err != nil {
		t.Fatalf("root v3 signed by its root key: %v", err)
	}
	wrong := NewEnvelope(RootType, b)
	_ = wrong.Sign(keys["content"])
	if err := SelfSigned(parsed, wrong); !errors.Is(err, ErrThreshold) {
		t.Fatalf("signed by the content key: %v, want threshold", err)
	}
	typed := NewEnvelope(ContentType, b)
	_ = typed.Sign(keys["root"])
	if err := SelfSigned(parsed, typed); !errors.Is(err, ErrPayloadType) {
		t.Fatalf("content payload type: %v, want payload_type", err)
	}
}
