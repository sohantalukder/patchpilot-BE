package identity

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

// fakeIdP is a minimal OIDC provider that signs real RS256 ID tokens.
type fakeIdP struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	claims   map[string]any // ID token claims; iss/iat/exp are filled in
	down     atomic.Bool    // when true, discovery answers 503
	verifier atomic.Value   // last code_verifier received at the token endpoint
	// signAlg and signKey override how tokens are signed (default RS256 with key),
	// for forged and wrong-algorithm tokens.
	signAlg jose.SignatureAlgorithm
	signKey any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key, claims: map[string]any{
		"sub": "user-1", "aud": "customer-api", "nonce": "n1",
		"email": "dev@example.test", "email_verified": true, "name": "Dev Customer",
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		if f.down.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/auth", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.verifier.Store(r.PostForm.Get("code_verifier"))
		writeJSON(w, map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 300, "id_token": f.sign(t)})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) sign(t *testing.T) string {
	claims := map[string]any{"iss": f.srv.URL, "iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix()}
	for k, v := range f.claims {
		claims[k] = v
	}
	return f.signClaims(t, claims)
}

// signClaims signs exactly claims (nil values are dropped).
func (f *fakeIdP) signClaims(t *testing.T, claims map[string]any) string {
	t.Helper()
	for k, v := range claims {
		if v == nil {
			delete(claims, k)
		}
	}
	alg, key := jose.RS256, any(f.key)
	if f.signAlg != "" {
		alg, key = f.signAlg, f.signKey
	}
	payload, _ := json.Marshal(claims)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: jose.JSONWebKey{Key: key, KeyID: "k1"}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	obj, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := obj.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *fakeIdP) provider() *OIDCProvider {
	return NewOIDCProvider(config.OIDC{
		IssuerURL: f.srv.URL, ClientID: "customer-api", ClientSecret: "secret",
		RedirectURL: "http://127.0.0.1:3000/api/v1/auth/callback", PublicOrigin: "http://127.0.0.1:3000",
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
