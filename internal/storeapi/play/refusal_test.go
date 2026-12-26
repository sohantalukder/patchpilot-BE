package play_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

// A refused key names Google's reason, or the HTTP status when Google gives none, never "()".
func TestRefusedKeyNamesTheReason(t *testing.T) {
	for _, c := range []struct {
		name, contentType, body string
		status                  int
		want                    string
	}{
		{"code and description", "application/json", `{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`, 400, "(invalid_grant: Invalid JWT Signature.)"},
		{"no code", "text/html", "<html>bad gateway</html>", 502, "(HTTP 502)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", c.contentType)
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			cl, err := play.New(context.Background(), storetest.ServiceAccountJSON(t), play.WithTestServer(srv.URL, srv.Client()))
			if err != nil {
				t.Fatal(err)
			}
			_, err = cl.Tracks(context.Background(), "com.example.app")
			if !errors.Is(err, play.ErrBadCredential) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "()") {
				t.Fatalf("err = %v, want ErrBadCredential with %q", err, c.want)
			}
		})
	}
}
