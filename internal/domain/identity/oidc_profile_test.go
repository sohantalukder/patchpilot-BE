package identity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

func TestAccountAPIAnswers(t *testing.T) {
	var posted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer expired":
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer taken":
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"field":"username","errorMessage":"usernameExistsMessage"}`))
				return
			}
			_, _ = w.Write([]byte(`{"username":"dev","email":"d@example.test","firstName":"Dev","lastName":"C"}`))
		default:
			if r.Method == http.MethodPost {
				buf := make([]byte, 512)
				n, _ := r.Body.Read(buf)
				posted = string(buf[:n])
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = w.Write([]byte(`{"username":"dev","email":"d@example.test","firstName":"Dev","lastName":"C","attributes":{"locale":["en"]}}`))
		}
	}))
	defer srv.Close()
	p := NewOIDCProvider(config.OIDC{ProfileAPIURL: srv.URL})
	ctx := context.Background()
	if _, err := p.GetProfile(ctx, "expired"); !errors.Is(err, ErrProviderSessionEnded) {
		t.Fatalf("401: %v", err)
	}
	var pe *ProfileError
	if err := p.UpdateProfile(ctx, "taken", Profile{Username: "x"}); !errors.As(err, &pe) || pe.Message != "That username is taken." {
		t.Fatalf("409: %v", err)
	}
	if err := p.UpdateProfile(ctx, "ok", Profile{FirstName: "Ana", LastName: "Lee", Username: "ana"}); err != nil {
		t.Fatal(err)
	}
	want := `{"username":"ana","email":"d@example.test","firstName":"Ana","lastName":"Lee","attributes":{"locale":["en"]}}`
	if posted != want {
		t.Fatalf("posted %s\nwant   %s", posted, want)
	}
}
