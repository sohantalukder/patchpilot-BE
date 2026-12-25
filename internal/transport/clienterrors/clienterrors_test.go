package clienterrors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

const origin = "https://console.patchpilot.test"

func post(t *testing.T, sink *opslog.Sink, from, body string) int {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/v1/client-errors", strings.NewReader(body))
	if from != "" {
		r.Header.Set("Origin", from)
	}
	w := httptest.NewRecorder()
	Handle(w, r, sink, origin)
	return w.Code
}

func TestHandleKeepsValidReportsMasked(t *testing.T) {
	sink, mem := opslog.NewMemory("customer-api", true)
	ok := `{"app":"customer","source":"browser","message":"TypeError: x is undefined (ppat_abcdefghijklmnopq)","stack":"at f (app.js:1:2)","url":"/orgs/o1/billing?token=abc","requestId":"r1"}`
	if code := post(t, sink, origin, ok); code != http.StatusAccepted {
		t.Fatalf("valid browser report = %d", code)
	}
	if code := post(t, sink, "", strings.Replace(ok, `"browser"`, `"next-server"`, 1)); code != http.StatusAccepted {
		t.Fatalf("server-side forward = %d", code)
	}
	for name, tc := range map[string]struct {
		from, body string
		want       int
	}{
		"other origin":  {"https://evil.test", ok, http.StatusForbidden},
		"unknown app":   {origin, strings.Replace(ok, `"customer"`, `"mobile"`, 1), http.StatusBadRequest},
		"unknown field": {origin, strings.Replace(ok, `"app"`, `"extra":1,"app"`, 1), http.StatusBadRequest},
		"no message":    {origin, `{"app":"web","source":"browser","message":" "}`, http.StatusBadRequest},
		"too large":     {origin, `{"app":"web","source":"browser","message":"` + strings.Repeat("a", MaxReport) + `"}`, http.StatusBadRequest},
	} {
		if code := post(t, sink, tc.from, tc.body); code != tc.want {
			t.Errorf("%s = %d, want %d", name, code, tc.want)
		}
	}
	_ = sink.Stop(context.Background())
	recs := mem.Records()
	if len(recs) != 2 {
		t.Fatalf("kept %d reports, want 2", len(recs))
	}
	c := recs[0].(opslog.Crash)
	if c.Service != "customer-web" || c.URL != "/orgs/o1/billing" || strings.Contains(c.Message, "ppat_") || c.RequestID != "r1" {
		t.Fatalf("crash = %+v", c)
	}
}
