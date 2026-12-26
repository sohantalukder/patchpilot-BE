//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

// Mailpit from the dev stack (infra/docker/compose.yaml).
const mailpitSMTP, mailpitAPI = "smtp://127.0.0.1:51025", "http://127.0.0.1:58025/api/v1"

func emailCodeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mailer, err := notify.LoadSMTP(func(k string) string {
		return map[string]string{"SMTP_URL": mailpitSMTP, "MAIL_FROM": "PatchPilot <no-reply@patchpilot.localhost>"}[k]
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	return customerServerWith(t, testLimits(t), func(s *identity.Service) {
		s.RequireEmailCodes(identity.EmailCodes{Store: authstore.NewIdentityStore(pool(t, customerURL)), Sender: mailer})
	})
}

// latestCode reads the newest sign-in code mailed to `to` after `since`.
func latestCode(t *testing.T, to string, since time.Time) string {
	t.Helper()
	for range 40 {
		res := get(t, http.DefaultClient, mailpitAPI+"/search?query="+url.QueryEscape("to:"+to+" subject:\"sign-in code\""))
		var list struct {
			Messages []struct {
				Subject string
				Created time.Time
			}
		}
		_ = json.NewDecoder(res.Body).Decode(&list)
		for _, m := range list.Messages {
			if m.Created.After(since) {
				if code := regexp.MustCompile(`\d{6}`).FindString(m.Subject); code != "" {
					return code
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("no sign-in code mailed to %s", to)
	return ""
}

func emailCodeCall(t *testing.T, srv *httptest.Server, method, path, origin string, pending *http.Cookie, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if pending != nil {
		req.AddCookie(pending)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// Founder decision 2026-12-26: every sign-in without an authenticator app
// finishes with a code PatchPilot emails, here through real Keycloak and mail.
func TestEmailCodeFinishesARealSignIn(t *testing.T) {
	srv := emailCodeServer(t)
	since := time.Now().Add(-time.Second)
	res := idpCallback(t, srv, "/orgs", customerAccount).finish(t, srv, "")
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Location"), "/sign-in/verify?returnTo=%2Forgs") {
		t.Fatalf("callback = %d %s, want a redirect to the code page", res.StatusCode, res.Header.Get("Location"))
	}
	var pending *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == customerAccount.cookie && c.Value != "" {
			t.Fatal("a session cookie was set before the code")
		}
		if c.Name == customerAccount.cookie+"_pending" {
			pending = c
		}
	}
	if pending == nil || !pending.HttpOnly || !pending.Secure {
		t.Fatalf("pending cookie = %+v", pending)
	}
	status := emailCodeCall(t, srv, http.MethodGet, "/v1/auth/email-code", "", pending, "")
	var info map[string]any
	_ = json.NewDecoder(status.Body).Decode(&info)
	if status.StatusCode != 200 || info["email"] != "d•••@example.test" || info["attemptsLeft"] != 5.0 {
		t.Fatalf("status = %d %v", status.StatusCode, info)
	}
	code := latestCode(t, customerAccount.username+"@example.test", since)

	if r := emailCodeCall(t, srv, http.MethodPost, "/v1/auth/email-code", "https://evil.example", pending, `{"code":"`+code+`"}`); r.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin = %d, want 403", r.StatusCode)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if r := emailCodeCall(t, srv, http.MethodPost, "/v1/auth/email-code", customerOrigin, pending, `{"code":"`+wrong+`"}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong code = %d, want 400", r.StatusCode)
	}
	ok := emailCodeCall(t, srv, http.MethodPost, "/v1/auth/email-code", customerOrigin, pending, `{"code":"`+code+`"}`)
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("right code = %d", ok.StatusCode)
	}
	var token string
	for _, c := range ok.Cookies() {
		if c.Name == customerAccount.cookie {
			token = c.Value
		}
	}
	if _, err := sessionClient(srv, customerOrigin, token).GetMe(context.Background(), req(&customerv1.GetMeRequest{})); err != nil {
		t.Fatalf("session after the code: %v", err)
	}
	if r := emailCodeCall(t, srv, http.MethodPost, "/v1/auth/email-code", customerOrigin, pending, `{"code":"`+code+`"}`); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("code reused = %d, want 401", r.StatusCode)
	}
}

// Someone with an authenticator app proved a second factor at the IdP and gets no email code.
func TestAnAuthenticatorAppSkipsTheEmailCode(t *testing.T) {
	srv := emailCodeServer(t)
	res := idpCallback(t, srv, "/", customer2FAAccount).finish(t, srv, "")
	if res.StatusCode != http.StatusFound || strings.HasPrefix(res.Header.Get("Location"), "/sign-in/verify") {
		t.Fatalf("callback = %d %s, want straight in", res.StatusCode, res.Header.Get("Location"))
	}
}
