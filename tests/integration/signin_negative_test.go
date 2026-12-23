//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
)

func getMe(client customerv1connect.SessionServiceClient) error {
	_, err := client.GetMe(context.Background(), connect.NewRequest(&customerv1.GetMeRequest{}))
	return err
}

func TestReplayedCallbackIsRejected(t *testing.T) {
	srv := customerServer(t)
	s := signIn(t, srv, "/")
	if res := get(t, noRedirect, srv.URL+"/v1/auth/callback?"+s.CallbackQuery); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("replayed callback = %d, want 400", res.StatusCode)
	}
}

func TestUnknownStateIsRejected(t *testing.T) {
	srv := customerServer(t)
	res := get(t, noRedirect, srv.URL+"/v1/auth/callback?state=forged-state-value&code=forged-code")
	if res.StatusCode != http.StatusBadRequest || len(res.Cookies()) != 0 {
		t.Fatalf("forged state = %d with cookies %v, want 400 and no cookie", res.StatusCode, res.Cookies())
	}
}

func TestIdPErrorCallbackIsRejected(t *testing.T) {
	srv := customerServer(t)
	if res := get(t, noRedirect, srv.URL+"/v1/auth/callback?error=access_denied&state=x"); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("IdP error callback = %d, want 400", res.StatusCode)
	}
}

func TestOpenRedirectIsNeutralised(t *testing.T) {
	srv := customerServer(t)
	if loc := signIn(t, srv, "//evil.example/steal").Location; loc != "/" {
		t.Fatalf("redirect after sign-in = %q, want \"/\"", loc)
	}
}

func TestSessionRPCRequiresTheAppOrigin(t *testing.T) {
	srv := customerServer(t)
	token := signIn(t, srv, "/").Token
	for _, origin := range []string{"", "https://evil.example", "http://127.0.0.1:3001"} {
		if err := getMe(sessionClient(srv, origin, token)); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("Origin %q: err = %v, want PermissionDenied", origin, err)
		}
	}
}

func TestSessionRPCRejectsMissingOrForgedCookie(t *testing.T) {
	srv := customerServer(t)
	token := signIn(t, srv, "/").Token
	forged := strings.Repeat("A", len(token))
	for name, tok := range map[string]string{"missing": "", "forged": forged, "oversized": strings.Repeat("x", 4096)} {
		if err := getMe(sessionClient(srv, customerOrigin, tok)); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s cookie: err = %v, want Unauthenticated", name, err)
		}
	}
}

func TestExpiredOrRevokedSessionsAreRejected(t *testing.T) {
	srv := customerServer(t)
	owner := pool(t, ownerURL)
	expire := map[string]string{
		"idle timeout":     "UPDATE auth.sessions SET idle_expires_at = now() - interval '1 second' WHERE token_hash = $1",
		"absolute timeout": "UPDATE auth.sessions SET idle_expires_at = now() - interval '2 seconds', absolute_expires_at = now() - interval '1 second' WHERE token_hash = $1",
		"revoked":          "UPDATE auth.sessions SET revoked_at = now() WHERE token_hash = $1",
	}
	for name, sql := range expire {
		token := signIn(t, srv, "/").Token
		if _, err := owner.Exec(context.Background(), sql, tokenHash(token)); err != nil {
			t.Fatal(err)
		}
		if err := getMe(sessionClient(srv, customerOrigin, token)); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s: err = %v, want Unauthenticated", name, err)
		}
	}
}

func TestOnlyHashesAreStored(t *testing.T) {
	srv := customerServer(t)
	token := signIn(t, srv, "/").Token
	var plain int
	err := pool(t, ownerURL).QueryRow(context.Background(),
		"SELECT count(*) FROM auth.sessions WHERE position(convert_to($1, 'UTF8') in token_hash) > 0 OR token_hash = convert_to($1, 'UTF8')", token).Scan(&plain)
	if err != nil || plain != 0 {
		t.Fatalf("found %d session rows containing the raw token (err %v)", plain, err)
	}
	var hashed int
	if err := pool(t, ownerURL).QueryRow(context.Background(), "SELECT count(*) FROM auth.sessions WHERE token_hash = $1", tokenHash(token)).Scan(&hashed); err != nil || hashed != 1 {
		t.Fatalf("hashed session rows = %d (err %v), want 1", hashed, err)
	}
}
