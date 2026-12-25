package webhooks

import (
	"errors"
	"testing"
	"time"
)

func TestSignatureVerifiesAndRefusesTamperingAndReplay(t *testing.T) {
	secret, body, at := "ppwh_example-secret-do-not-use", []byte(`{"id":"evt"}`), time.Unix(1767225600, 0)
	h := Sign(secret, at, body)
	// The same vector, computed with Python's hmac module, is in the public docs.
	if want := "t=1767225600,v1=a152e94b45357d6429f979f46b452a170100fff4611b1de5bf234ceb5e510436"; h != want {
		t.Fatalf("header = %s, want %s", h, want)
	}
	if err := Verify(secret, h, body, at.Add(time.Minute), 5*time.Minute); err != nil {
		t.Fatalf("valid signature: %v", err)
	}
	if err := Verify(secret, "v1=00,"+h, body, at, 5*time.Minute); err != nil {
		t.Fatalf("a second v1 (rotation) must still verify: %v", err)
	}
	for name, c := range map[string]struct {
		header string
		body   string
		now    time.Time
	}{
		"tampered body":   {h, `{"id":"evx"}`, at},
		"other secret":    {Sign("ppwh_other", at, body), string(body), at},
		"replayed later":  {h, string(body), at.Add(6 * time.Minute)},
		"from the future": {h, string(body), at.Add(-6 * time.Minute)},
		"no timestamp":    {"v1=" + h[len("t=1767225600,v1="):], string(body), at},
		"empty":           {"", string(body), at},
	} {
		if err := Verify(secret, c.header, []byte(c.body), c.now, 5*time.Minute); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: err = %v, want ErrSignature", name, err)
		}
	}
}
