//go:build integration

package integration

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"sync"
	"testing"
	"time"
)

// The staff realm accepts codes one 30 s step either side of now and never the
// same code twice (otpPolicyLookAheadWindow 1, otpPolicyCodeReusable false).
var totpState struct {
	sync.Mutex
	last int64
}

// nextTOTP returns an RFC 6238 HMAC-SHA256 code for a step Keycloak still
// accepts and nobody has used, waiting for the next step if needed. A previous
// test run may have used steps up to now+1, so a fresh process starts at now+2.
// The customer realm uses HMAC-SHA1, which common authenticator apps expect.
func nextTOTP(t *testing.T, secret string, alg func() hash.Hash) string {
	t.Helper()
	totpState.Lock()
	defer totpState.Unlock()
	if totpState.last == 0 {
		totpState.last = time.Now().Unix()/30 + 1
	}
	for {
		now := time.Now().Unix() / 30
		step := max(totpState.last+1, now-1)
		if step <= now+1 {
			totpState.last = step
			return totpWith(alg, []byte(secret), step)
		}
		time.Sleep(time.Until(time.Unix((now+1)*30, 0)) + 100*time.Millisecond)
	}
}

func totp(key []byte, step int64) string { return totpWith(sha256.New, key, step) }

func totpWith(alg func() hash.Hash, key []byte, step int64) string {
	mac := hmac.New(alg, key)
	_ = binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	o := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[o:o+4])&0x7fffffff)%1_000_000)
}

// RFC 6238 appendix B, SHA-256, 8 digits truncated to 6: guards the helper itself.
func TestTOTPMatchesRFC6238Vector(t *testing.T) {
	if got := totp([]byte("12345678901234567890123456789012"), 59/30); got != "119246" {
		t.Fatalf("totp = %s, want 119246", got)
	}
}

// RFC 6238 appendix B, SHA-1.
func TestTOTPSHA1MatchesRFC6238Vector(t *testing.T) {
	if got := totpWith(sha1.New, []byte("12345678901234567890"), 59/30); got != "287082" {
		t.Fatalf("totp = %s, want 287082", got)
	}
}
