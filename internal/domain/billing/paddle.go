package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	paddle "github.com/PaddleHQ/paddle-go-sdk/v4"

	"github.com/google/uuid"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

// WebhookTolerance is how far a webhook's signed timestamp may be from now.
// A replay inside it is stopped by the event ID's unique key.
const WebhookTolerance = 5 * time.Minute

// apiTimeout bounds each call to Paddle; the SDK's HTTP client has none.
const apiTimeout = 15 * time.Second

// ErrUnavailable means Paddle isn't configured here, or the plan can't be bought yet.
var ErrUnavailable = errors.New("paid plans are not available yet")

// ErrSignature means a webhook didn't carry a valid, current Paddle signature.
var ErrSignature = errors.New("invalid webhook signature")

// Paddle calls Paddle's API and verifies its webhooks through the official
// SDK (ADR-0019 §5). A nil *Paddle means billing is off.
type Paddle struct {
	sdk      *paddle.SDK
	verifier *paddle.WebhookVerifier
	sandbox  bool
}

// NewPaddle connects to Paddle's sandbox or live API. baseURL, when not
// empty, replaces Paddle's (tests point it at a local fake).
func NewPaddle(apiKey, webhookSecret string, sandbox bool, baseURL string) (*Paddle, error) {
	url := paddle.ProductionBaseURL
	if sandbox {
		url = paddle.SandboxBaseURL
	}
	if baseURL != "" {
		url = baseURL
	}
	sdk, err := paddle.New(apiKey, paddle.WithBaseURL(url))
	if err != nil {
		return nil, fmt.Errorf("paddle client: %w", err)
	}
	return &Paddle{sdk: sdk, verifier: paddle.NewWebhookVerifier(webhookSecret, paddle.VerifierWithTimestampTolerance(WebhookTolerance)), sandbox: sandbox}, nil
}

// Verify checks r's Paddle-Signature over its raw body, which it leaves readable.
func (p *Paddle) Verify(r *http.Request) error {
	ok, err := p.verifier.Verify(r)
	if err != nil || !ok {
		return ErrSignature
	}
	return nil
}

// Admit refuses simulated events outside the sandbox: a live simulation
// carries sample entities and must never change real billing.
func (p *Paddle) Admit(ev Event) error {
	if ev.Simulated() && !p.sandbox {
		return fmt.Errorf("%w: simulated events are accepted on the sandbox only", ErrBadEvent)
	}
	return nil
}

// Checkout creates a transaction for priceID that names orgID in its
// custom_data, and returns the URL of Paddle's hosted checkout for it.
func (p *Paddle) Checkout(ctx context.Context, priceID string, orgID uuid.UUID) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	txn, err := p.sdk.CreateTransaction(ctx, &paddle.CreateTransactionRequest{
		Items:      []paddle.CreateTransactionItems{*paddle.NewCreateTransactionItemsTransactionItemFromCatalog(&paddle.TransactionItemFromCatalog{PriceID: priceID, Quantity: 1})},
		CustomData: paddle.CustomData{"org_id": orgID.String()},
	})
	if errors.Is(err, paddle.ErrTransactionDefaultCheckoutURLNotSet) {
		return "", fmt.Errorf("%w: Paddle has no default payment link set", ErrUnavailable)
	}
	if err != nil {
		return "", fmt.Errorf("paddle create transaction: %w", err)
	}
	if txn.Checkout == nil || txn.Checkout.URL == nil || *txn.Checkout.URL == "" {
		return "", fmt.Errorf("%w: Paddle has no default payment link set", ErrUnavailable)
	}
	return *txn.Checkout.URL, nil
}

// ChangePlan moves a subscription to priceID, prorated now.
func (p *Paddle) ChangePlan(ctx context.Context, subscriptionID, priceID string) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	mode := paddle.ProrationBillingModeProratedImmediately
	_, err := p.sdk.UpdateSubscription(ctx, &paddle.UpdateSubscriptionRequest{
		SubscriptionID: subscriptionID,
		Items: paddle.NewPatchField([]paddle.UpdateSubscriptionItems{
			*paddle.NewUpdateSubscriptionItemsSubscriptionUpdateItemFromCatalog(&paddle.SubscriptionUpdateItemFromCatalog{PriceID: priceID, Quantity: 1}),
		}),
		ProrationBillingMode: paddle.NewPatchField(mode),
	})
	if err != nil {
		return fmt.Errorf("paddle update subscription: %w", err)
	}
	return nil
}

// Portal returns a short-lived link to the customer's Paddle portal.
func (p *Paddle) Portal(ctx context.Context, customerID, subscriptionID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req := &paddle.CreateCustomerPortalSessionRequest{CustomerID: customerID}
	if subscriptionID != "" {
		req.SubscriptionIDs = []string{subscriptionID}
	}
	s, err := p.sdk.CreateCustomerPortalSession(ctx, req)
	if err != nil {
		return "", fmt.Errorf("paddle portal session: %w", err)
	}
	return s.URLs.General.Overview, nil
}

// InvoiceURL returns a short-lived link to a transaction's invoice PDF.
func (p *Paddle) InvoiceURL(ctx context.Context, transactionID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	inv, err := p.sdk.GetTransactionInvoice(ctx, &paddle.GetTransactionInvoiceRequest{TransactionID: transactionID})
	if err != nil {
		return "", fmt.Errorf("paddle invoice: %w", err)
	}
	return inv.URL, nil
}

// Subscription reads a subscription's current state from Paddle, for reconciliation.
func (p *Paddle) Subscription(ctx context.Context, id string) (SubscriptionUpdate, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	s, err := p.sdk.GetSubscription(ctx, &paddle.GetSubscriptionRequest{SubscriptionID: id})
	if err != nil {
		return SubscriptionUpdate{}, fmt.Errorf("paddle get subscription: %w", err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		return SubscriptionUpdate{}, err
	}
	return ParseSubscription(b)
}

// Open reads the Paddle configuration and returns the adapter, or nil when
// billing is off (no keys set).
func Open(getenv func(string) string, env config.Env) (*Paddle, error) {
	c, err := config.LoadPaddle(getenv, env)
	if err != nil {
		return nil, fmt.Errorf("invalid billing configuration: %w", err)
	}
	if !c.Enabled {
		return nil, nil
	}
	return NewPaddle(c.APIKey, c.WebhookSecret, c.Sandbox, "")
}
