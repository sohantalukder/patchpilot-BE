//go:build integration

package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// webhookSecret signs the fake Paddle's webhooks (ADR-0019 §6).
const webhookSecret = "pdl_ntfset_integration_test_secret"

// fakePaddle stands in for Paddle's API in tests only: it answers the calls
// the adapter makes and remembers what it was asked. Subscriptions it serves
// to reconciliation are set by the test.
type fakePaddle struct {
	mu            sync.Mutex
	checkoutOrgs  []string
	changes       []string // subscription:price
	portals       []string // customer IDs
	subscriptions map[string]string
}

var (
	paddleOnce sync.Once
	paddleAPI  *fakePaddle
	paddleURL  string
)

// testPaddle returns the adapter pointed at the shared fake Paddle API.
func testPaddle(t *testing.T) *billing.Paddle {
	t.Helper()
	paddleOnce.Do(func() {
		paddleAPI = &fakePaddle{subscriptions: map[string]string{}}
		paddleURL = httptest.NewServer(paddleAPI).URL // lives for the whole test binary
	})
	p, err := billing.NewPaddle("pdl_sdbx_apikey_integration", webhookSecret, true, paddleURL)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *fakePaddle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/transactions":
		var in struct {
			CustomData map[string]string `json:"custom_data"`
		}
		_ = json.Unmarshal(body, &in)
		f.checkoutOrgs = append(f.checkoutOrgs, in.CustomData["org_id"])
		fmt.Fprintf(w, `{"data":{"id":"%s","status":"ready","checkout":{"url":"https://pay.example.test/?_ptxn=1"}}}`, paddleID("txn"))
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/subscriptions/"):
		var in struct {
			Items []struct {
				PriceID string `json:"price_id"`
			} `json:"items"`
		}
		_ = json.Unmarshal(body, &in)
		f.changes = append(f.changes, strings.TrimPrefix(r.URL.Path, "/subscriptions/")+":"+in.Items[0].PriceID)
		fmt.Fprint(w, `{"data":{}}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/subscriptions/"):
		s, ok := f.subscriptions[strings.TrimPrefix(r.URL.Path, "/subscriptions/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"type":"request_error","code":"entity_not_found","detail":"not found"}}`)
			return
		}
		fmt.Fprintf(w, `{"data":%s}`, s)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/portal-sessions"):
		f.portals = append(f.portals, strings.Split(r.URL.Path, "/")[2])
		fmt.Fprint(w, `{"data":{"urls":{"general":{"overview":"https://portal.example.test/session"}}}}`)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/invoice"):
		fmt.Fprint(w, `{"data":{"url":"https://invoices.example.test/inv.pdf"}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":{"type":"request_error","code":"not_found","detail":"no route"}}`)
	}
}

// paddleID makes a Paddle-shaped ID: prefix, underscore, 26 lowercase letters and digits.
func paddleID(prefix string) string {
	return prefix + "_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:26]
}

// event is a Paddle notification body.
func event(eventType string, occurred time.Time, data string) (string, string) {
	id := paddleID("evt")
	return id, fmt.Sprintf(`{"event_id":%q,"event_type":%q,"occurred_at":%q,"notification_id":"ntf_x","data":%s}`,
		id, eventType, occurred.UTC().Format(time.RFC3339Nano), data)
}

// subscriptionJSON is a Paddle subscription entity for org on price.
func subscriptionJSON(subID, customerID string, org uuid.UUID, price, status string, updated time.Time) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"customer_id":%q,"custom_data":{"org_id":%q},"items":[{"price":{"id":%q}}],
		"current_billing_period":{"starts_at":"2026-12-01T00:00:00Z","ends_at":"2027-01-01T00:00:00Z"},"scheduled_change":null,"updated_at":%q}`,
		subID, status, customerID, org, price, updated.UTC().Format(time.RFC3339Nano))
}

// postWebhook signs body like Paddle (ts:body, HMAC-SHA256) at signedAt and posts it.
func postWebhook(t *testing.T, srv *httptest.Server, body string, signedAt time.Time, secret string) *http.Response {
	t.Helper()
	ts := strconv.FormatInt(signedAt.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + ":" + body))
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/billing/paddle/webhook", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Paddle-Signature", "ts="+ts+";h1="+hex.EncodeToString(mac.Sum(nil)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// deliver posts a signed event and processes it in the worker right away.
func deliver(t *testing.T, srv *httptest.Server, eventType string, occurred time.Time, data string) string {
	t.Helper()
	id, body := event(eventType, occurred, data)
	if res := postWebhook(t, srv, body, time.Now(), webhookSecret); res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("webhook %s: %d %s", eventType, res.StatusCode, b)
	}
	processEvent(t, id)
	return id
}

func processEvent(t *testing.T, id string) {
	t.Helper()
	if err := worker.ProcessBillingEvent(context.Background(), pool(t, workerURL), slog.New(slog.NewTextHandler(io.Discard, nil)), id); err != nil {
		t.Fatalf("process %s: %v", id, err)
	}
}

// eventState reads a stored event's status and error through the worker's policy.
func eventState(t *testing.T, id string) (status, reason string) {
	t.Helper()
	var r *string
	if err := pool(t, workerURL).QueryRow(context.Background(), "SELECT status, error FROM billing_events WHERE event_id = $1", id).Scan(&status, &r); err != nil {
		t.Fatalf("event %s: %v", id, err)
	}
	if r != nil {
		reason = *r
	}
	return status, reason
}

// setPrice gives a plan's version 1 a Paddle price through the staff role's grant, and returns it.
func setPrice(t *testing.T, code string) string {
	t.Helper()
	ctx := context.Background()
	var price *string
	if err := pool(t, adminURL).QueryRow(ctx, "SELECT provider_price_id FROM plans WHERE code = $1 AND version = 1", code).Scan(&price); err != nil {
		t.Fatal(err)
	}
	if price != nil {
		return *price
	}
	id := paddleID("pri")
	if _, err := pool(t, adminURL).Exec(ctx, "UPDATE plans SET provider_price_id = $1 WHERE code = $2 AND version = 1 AND provider_price_id IS NULL", id, code); err != nil {
		t.Fatal(err)
	}
	return setPrice(t, code)
}

// onPlan puts org on a paid plan through the worker's policy, for tests
// whose subject isn't billing but need more than Free allows.
func onPlan(t *testing.T, org uuid.UUID, code string) {
	t.Helper()
	ctx := context.Background()
	err := db.InTenantTx(ctx, pool(t, workerURL), org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO subscriptions (org_id, plan_id, status, provider_subscription_id, provider_customer_id, provider_updated_at)
			SELECT $1, id, 'active', $3, $4, now() FROM plans WHERE code = $2 AND version = 1
			ON CONFLICT (org_id) DO UPDATE SET plan_id = EXCLUDED.plan_id, status = 'active', past_due_since = NULL`, org, code, paddleID("sub"), paddleID("ctm"))
		return err
	})
	if err != nil {
		t.Fatalf("put %s on %s: %v", org, code, err)
	}
}
