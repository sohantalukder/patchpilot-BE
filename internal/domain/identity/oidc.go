package identity

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

// OIDCProvider talks to a real IdP with go-oidc. Discovery is lazy and retried
// on the next call after a failure, so an IdP outage makes sign-in return
// ErrProviderUnavailable instead of stopping the API from starting.
type OIDCProvider struct {
	cfg    config.OIDC
	client *http.Client

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// NewOIDCProvider prepares a provider; it makes no network calls.
func NewOIDCProvider(cfg config.OIDC) *OIDCProvider {
	return &OIDCProvider{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

func (p *OIDCProvider) ready() (*oauth2.Config, *oidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	// The provider keeps this context for later JWKS refreshes, so it must not
	// be a request context that gets cancelled; the client carries the timeout.
	ctx := oidc.ClientContext(context.Background(), p.client)
	prov, err := oidc.NewProvider(ctx, p.cfg.IssuerURL)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: discovery: %v", ErrProviderUnavailable, err)
	}
	p.oauth = &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     prov.Endpoint(),
		RedirectURL:  p.cfg.RedirectURL,
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}
	p.verifier = prov.Verifier(&oidc.Config{ClientID: p.cfg.ClientID})
	return p.oauth, p.verifier, nil
}

// AuthCodeURL builds the authorization request with state, nonce and PKCE S256.
func (p *OIDCProvider) AuthCodeURL(_ context.Context, state, nonce, codeVerifier string, reauth bool) (string, error) {
	oc, _, err := p.ready()
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(codeVerifier)}
	if p.cfg.RequiredACR != "" {
		opts = append(opts, oauth2.SetAuthURLParam("acr_values", p.cfg.RequiredACR))
	}
	if reauth {
		opts = append(opts, oauth2.SetAuthURLParam("max_age", "0"), oauth2.SetAuthURLParam("prompt", "login"))
	}
	return oc.AuthCodeURL(state, opts...), nil
}

// Exchange redeems the code with the PKCE verifier and verifies the ID token
// (signature, issuer, audience, expiry), its nonce and, when configured, that
// its acr is the required one.
func (p *OIDCProvider) Exchange(ctx context.Context, code, codeVerifier, nonce string) (Claims, error) {
	oc, verifier, err := p.ready()
	if err != nil {
		return Claims{}, err
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, p.client)
	tok, err := oc.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return Claims{}, fmt.Errorf("%w: code exchange: %v", ErrInvalidLogin, err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return Claims{}, fmt.Errorf("%w: no id_token in token response", ErrInvalidLogin)
	}
	idt, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: id_token: %v", ErrInvalidLogin, err)
	}
	if idt.Nonce != nonce {
		return Claims{}, fmt.Errorf("%w: nonce mismatch", ErrInvalidLogin)
	}
	var extra struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		ACR           string `json:"acr"`
		AuthTime      int64  `json:"auth_time"`
	}
	if err := idt.Claims(&extra); err != nil {
		return Claims{}, fmt.Errorf("%w: claims: %v", ErrInvalidLogin, err)
	}
	if p.cfg.RequiredACR != "" && extra.ACR != p.cfg.RequiredACR {
		return Claims{}, fmt.Errorf("%w: acr %q is not the required %q", ErrInvalidLogin, truncate(extra.ACR, 64), p.cfg.RequiredACR)
	}
	c := Claims{Issuer: idt.Issuer, Subject: idt.Subject, Name: truncate(extra.Name, 200)}
	if extra.AuthTime > 0 {
		c.AuthTime = time.Unix(extra.AuthTime, 0)
	}
	if extra.EmailVerified {
		c.Email = truncate(extra.Email, 320)
	}
	return c, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
