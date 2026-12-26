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
	logout   *oidc.IDTokenVerifier
}

// signingAlgs are the only ID token and logout token algorithms accepted,
// whatever the IdP's discovery document advertises.
var signingAlgs = []string{oidc.RS256, oidc.PS256, oidc.ES256}

// backchannelLogoutEvent is the events member every logout token must carry.
const backchannelLogoutEvent = "http://schemas.openid.net/event/backchannel-logout"

// logoutTokenMaxAge bounds how old (by iat) a logout token may be.
const logoutTokenMaxAge = 5 * time.Minute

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
	p.verifier = prov.Verifier(&oidc.Config{ClientID: p.cfg.ClientID, SupportedSigningAlgs: signingAlgs})
	// Logout tokens may omit exp (OIDC Back-Channel Logout 1.0 §2.4), so
	// freshness is checked on iat in VerifyLogoutToken instead.
	p.logout = prov.Verifier(&oidc.Config{ClientID: p.cfg.ClientID, SupportedSigningAlgs: signingAlgs, SkipExpiryCheck: true})
	return p.oauth, p.verifier, nil
}

// AuthCodeURL builds the authorization request with state, nonce and PKCE S256.
func (p *OIDCProvider) AuthCodeURL(_ context.Context, state, nonce, codeVerifier string, mode LoginMode) (string, error) {
	oc, _, err := p.ready()
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(codeVerifier)}
	if p.cfg.RequiredACR != "" {
		opts = append(opts, oauth2.SetAuthURLParam("acr_values", p.cfg.RequiredACR))
	}
	switch mode {
	case LoginReauth:
		opts = append(opts, oauth2.SetAuthURLParam("max_age", "0"), oauth2.SetAuthURLParam("prompt", "login"))
	case LoginTwoFactorSetup:
		// No forced sign-in: the live IdP session is enough to add a factor
		// (founder decision 2026-12-26, a recorded deviation from ASVS V7.5.1).
	}
	if (mode == LoginReauth || mode == LoginTwoFactorSetup) && p.cfg.StepUpACR != "" {
		opts = append(opts, oauth2.SetAuthURLParam("acr_values", p.cfg.StepUpACR))
	}
	extra := p.cfg.TwoFactorSetupParams
	if action, ok := accountAction[mode]; ok {
		if extra = p.cfg.AccountActions[action]; extra == nil {
			return "", ErrActionUnavailable
		}
	} else if mode != LoginTwoFactorSetup {
		extra = nil
	}
	for k, vs := range extra {
		opts = append(opts, oauth2.SetAuthURLParam(k, vs[0]))
	}
	return oc.AuthCodeURL(state, opts...), nil
}

// Exchange redeems the code with the PKCE verifier and verifies the ID token
// (signature, issuer, audience, expiry), its nonce and, when configured, that
// its acr is the required one. When step-up requires 2FA, AuthTime is kept
// only if the sign-in proved a second factor.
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
		Email         string   `json:"email"`
		EmailVerified bool     `json:"email_verified"`
		Name          string   `json:"name"`
		Username      string   `json:"preferred_username"`
		ACR           string   `json:"acr"`
		AMR           []string `json:"amr"`
		AuthTime      int64    `json:"auth_time"`
	}
	if err := idt.Claims(&extra); err != nil {
		return Claims{}, fmt.Errorf("%w: claims: %v", ErrInvalidLogin, err)
	}
	if p.cfg.RequiredACR != "" && extra.ACR != p.cfg.RequiredACR {
		return Claims{}, fmt.Errorf("%w: acr %q is not the required %q", ErrInvalidLogin, truncate(extra.ACR, 64), p.cfg.RequiredACR)
	}
	c := Claims{Issuer: idt.Issuer, Subject: idt.Subject, Name: truncate(extra.Name, 200), Username: truncate(extra.Username, 200)}
	c.TwoFactor = (p.cfg.StepUpACR != "" && extra.ACR == p.cfg.StepUpACR) || provesSecondFactor(extra.AMR)
	// When step-up requires 2FA, only an authentication that proved a second
	// factor counts as recent for step-up checks; any other sign-in still works
	// but carries no auth_time.
	if extra.AuthTime > 0 && (!p.cfg.StepUpRequiresTwoFactor || c.TwoFactor) {
		c.AuthTime = time.Unix(extra.AuthTime, 0)
	}
	if extra.EmailVerified {
		c.Email = truncate(extra.Email, 320)
	}
	return c, nil
}

// VerifyLogoutToken checks a back-channel logout token: signature, issuer and
// audience as for ID tokens, a recent iat, the back-channel logout event, a
// subject, and no nonce (so an ID token can't be passed off as one).
func (p *OIDCProvider) VerifyLogoutToken(ctx context.Context, rawToken string) (string, string, error) {
	if _, _, err := p.ready(); err != nil {
		return "", "", err
	}
	tok, err := p.logout.Verify(ctx, rawToken)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidLogout, err)
	}
	var c struct {
		Events map[string]any `json:"events"`
		Nonce  *string        `json:"nonce"`
	}
	if err := tok.Claims(&c); err != nil {
		return "", "", fmt.Errorf("%w: claims: %v", ErrInvalidLogout, err)
	}
	switch {
	case c.Events == nil || c.Events[backchannelLogoutEvent] == nil:
		return "", "", fmt.Errorf("%w: no back-channel logout event", ErrInvalidLogout)
	case c.Nonce != nil:
		return "", "", fmt.Errorf("%w: nonce present", ErrInvalidLogout)
	case tok.Subject == "":
		// shortcut: sid-only tokens are refused because sessions are not keyed by IdP sid; store sid if an IdP sends only sid.
		return "", "", fmt.Errorf("%w: no subject", ErrInvalidLogout)
	case tok.IssuedAt.IsZero() || time.Since(tok.IssuedAt) > logoutTokenMaxAge || time.Until(tok.IssuedAt) > time.Minute:
		return "", "", fmt.Errorf("%w: iat outside the accepted window", ErrInvalidLogout)
	}
	return tok.Issuer, tok.Subject, nil
}

// secondFactors are the RFC 8176 amr values that prove a factor beyond a password.
var secondFactors = map[string]bool{"otp": true, "mfa": true, "hwk": true, "swk": true, "sc": true, "fpt": true, "face": true}

func provesSecondFactor(amr []string) bool {
	for _, m := range amr {
		if secondFactors[m] {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
