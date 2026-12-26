//go:build integration

package integration

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// testWebhookConfig is what customer-api and the worker read in the test
// environment, including the loopback knob config refuses everywhere else.
func testWebhookConfig(t *testing.T) config.Webhooks {
	t.Helper()
	c, err := config.LoadWebhooks(func(k string) string {
		return map[string]string{"WEBHOOK_SECRET_KEY": "webhook-secrets-key-local-dev-only-0001", "WEBHOOK_TEST_ALLOW_LOOPBACK": "true"}[k]
	}, config.Test)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func testSealer(t *testing.T) *sealing.Sealer {
	t.Helper()
	s, err := webhooks.NewSealer(testWebhookConfig(t).SecretKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testWebhookGuard(t *testing.T) webhooks.Guard {
	return webhooks.Guard{AllowLoopback: testWebhookConfig(t).AllowLoopback}
}

func webhooksClient(srv *httptest.Server, p person) customerv1connect.WebhooksClient {
	return customerv1connect.NewWebhooksClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// received is one request an endpoint got.
type received struct {
	header http.Header
	body   []byte
	event  struct {
		ID             string         `json:"id"`
		Type           string         `json:"type"`
		OrganizationID string         `json:"organizationId"`
		Data           map[string]any `json:"data"`
	}
}

// receiver is a customer's HTTPS endpoint: it records every request and answers status.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	got    []received
	status int
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{status: http.StatusOK}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var rec received
		rec.header = req.Header.Clone()
		rec.body, _ = io.ReadAll(req.Body)
		if err := json.Unmarshal(rec.body, &rec.event); err != nil {
			t.Errorf("webhook body is not JSON: %s", rec.body)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got = append(r.got, rec)
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) answer(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = status
}

// take returns and forgets what arrived so far.
func (r *receiver) take() []received {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.got
	r.got = nil
	return out
}

// dispatch runs the worker's delivery job now, trusting the receiver's certificate.
func dispatch(t *testing.T, r *receiver) int {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(r.Certificate())
	guard := testWebhookGuard(t)
	hooks := worker.Webhooks{Secrets: testSealer(t), Guard: guard, Client: webhooks.NewClient(webhooks.ClientConfig{Guard: guard, RootCAs: roots})}
	n, err := worker.DispatchWebhooks(context.Background(), pool(t, workerURL), hooks, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	return n
}
