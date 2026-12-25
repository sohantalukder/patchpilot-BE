package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const secret = "pdl_ntfset_test_secret_value"

func signed(body string, at time.Time, key string) *http.Request {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + ":" + body))
	r := httptest.NewRequest(http.MethodPost, "/v1/billing/paddle/webhook", strings.NewReader(body))
	r.Header.Set("Paddle-Signature", "ts="+ts+";h1="+hex.EncodeToString(mac.Sum(nil)))
	return r
}

func TestAdmitSimulatedOnlyOnSandbox(t *testing.T) {
	real, sim := Event{ID: "evt_01h04vsc0qhwtsbsxh3422wjs4"}, Event{ID: "ntfsimevt_01h04vsc0qhwtsbsxh3422wjs4"}
	sandbox, _ := NewPaddle("pdl_sdbx_apikey_test", secret, true, "")
	live, _ := NewPaddle("pdl_live_apikey_test", secret, false, "")
	if sandbox.Admit(real) != nil || sandbox.Admit(sim) != nil || live.Admit(real) != nil {
		t.Error("a real event, or a simulated one on the sandbox, was refused")
	}
	if err := live.Admit(sim); !errors.Is(err, ErrBadEvent) {
		t.Errorf("live Admit(simulated) = %v, want ErrBadEvent", err)
	}
}

func TestVerifyWebhook(t *testing.T) {
	p, err := NewPaddle("pdl_sdbx_apikey_test", secret, true, "")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"event_id":"evt_01h04vsc0qhwtsbsxh3422wjs4"}`
	r := signed(body, time.Now(), secret)
	if err := p.Verify(r); err != nil {
		t.Fatalf("valid signature: %v", err)
	}
	if b, _ := io.ReadAll(r.Body); string(b) != body {
		t.Errorf("body after Verify = %q, want it readable", b)
	}
	tampered := signed(body, time.Now(), secret)
	tampered.Body = io.NopCloser(strings.NewReader(strings.Replace(body, "evt_", "evt_X", 1)))
	missing := signed(body, time.Now(), secret)
	missing.Header.Del("Paddle-Signature")
	for name, r := range map[string]*http.Request{
		"wrong secret":  signed(body, time.Now(), "another"),
		"old timestamp": signed(body, time.Now().Add(-WebhookTolerance-time.Minute), secret),
		"future":        signed(body, time.Now().Add(WebhookTolerance+time.Minute), secret),
		"tampered body": tampered,
		"no header":     missing,
	} {
		if err := p.Verify(r); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: err = %v, want ErrSignature", name, err)
		}
	}
}

func TestPaddleAPICalls(t *testing.T) {
	org := uuid.MustParse(testOrg)
	var sentOrg, sentAuth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sentAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/transactions":
			var body struct {
				CustomData map[string]string `json:"custom_data"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentOrg = body.CustomData["org_id"]
			fmt.Fprint(w, `{"data":{"id":`+testTxn+`,"status":"ready","checkout":{"url":"https://pay.example/checkout?_ptxn=txn_1"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/subscriptions/"+strings.Trim(testSub, `"`):
			fmt.Fprint(w, `{"data":`+validSub+`}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"type":"request_error","code":"not_found","detail":"no"}}`)
		}
	}))
	defer api.Close()
	p, err := NewPaddle("pdl_sdbx_apikey_test", secret, true, api.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	url, err := p.Checkout(ctx, strings.Trim(testPri, `"`), org)
	if err != nil || url != "https://pay.example/checkout?_ptxn=txn_1" || sentOrg != testOrg || !strings.Contains(sentAuth, "pdl_sdbx_apikey_test") {
		t.Errorf("Checkout = %q, %v (org sent %q, auth %q)", url, err, sentOrg, sentAuth)
	}
	s, err := p.Subscription(ctx, strings.Trim(testSub, `"`))
	if err != nil || s.OrgID != org || s.Status != StatusActive {
		t.Errorf("Subscription = %+v, %v", s, err)
	}
	if _, err := p.Subscription(ctx, "sub_01h04vsc0qhwtsbsxh3422wjs9"); err == nil {
		t.Error("unknown subscription: want an error")
	}
}

func TestCheckoutWithoutDefaultPaymentLinkIsUnavailable(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"type":"request_error","code":"transaction_default_checkout_url_not_set","detail":"no default payment link"}}`)
	}))
	defer api.Close()
	p, err := NewPaddle("pdl_sdbx_apikey_test", secret, true, api.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Checkout(context.Background(), strings.Trim(testPri, `"`), uuid.MustParse(testOrg)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Checkout = %v, want ErrUnavailable", err)
	}
}
