package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// Service runs the login flow and session lifecycle.
type Service struct {
	store    Store
	provider Provider
	timeouts Timeouts
}

// NewService wires the service to its store and IdP.
func NewService(store Store, provider Provider, timeouts Timeouts) *Service {
	return &Service{store: store, provider: provider, timeouts: timeouts}
}

// StartLogin records a single-use login flow and returns the IdP URL to send
// the browser to. reauth forces a fresh IdP authentication (step-up).
func (s *Service) StartLogin(ctx context.Context, returnTo string, reauth bool) (string, error) {
	state, nonce, verifier := newSecret(), newSecret(), oauth2.GenerateVerifier()
	authURL, err := s.provider.AuthCodeURL(ctx, state, nonce, verifier, reauth)
	if err != nil {
		return "", err
	}
	if err := s.store.DeleteExpiredLoginFlows(ctx); err != nil {
		return "", fmt.Errorf("delete expired login flows: %w", err)
	}
	flow := LoginFlow{StateHash: hashSecret(state), CodeVerifier: verifier, Nonce: nonce, ReturnTo: SafeReturnTo(returnTo)}
	if err := s.store.InsertLoginFlow(ctx, flow, s.timeouts.LoginFlow); err != nil {
		return "", fmt.Errorf("insert login flow: %w", err)
	}
	return authURL, nil
}

// Session is a newly issued session token and where to send the browser next.
type Session struct {
	Token    string
	ReturnTo string
}

// CompleteLogin consumes the flow for state, verifies the IdP's answer and
// issues a session. Rejected sign-ins and new sessions are recorded as events.
func (s *Service) CompleteLogin(ctx context.Context, state, code string) (Session, error) {
	session, identityID, err := s.completeLogin(ctx, state, code)
	switch {
	case err == nil:
		err = s.record(ctx, identityID, "session.sign_in", "success")
	case errors.Is(err, ErrInvalidLogin):
		err = errors.Join(err, s.record(ctx, uuid.Nil, "session.sign_in", "failure"))
	}
	if err != nil {
		return Session{}, err
	}
	return session, nil
}

func (s *Service) completeLogin(ctx context.Context, state, code string) (Session, uuid.UUID, error) {
	if state == "" || code == "" || len(state) > 128 || len(code) > 4096 {
		return Session{}, uuid.Nil, ErrInvalidLogin
	}
	flow, err := s.store.TakeLoginFlow(ctx, hashSecret(state))
	if errors.Is(err, ErrNotFound) {
		return Session{}, uuid.Nil, fmt.Errorf("%w: unknown, used or expired state", ErrInvalidLogin)
	}
	if err != nil {
		return Session{}, uuid.Nil, fmt.Errorf("take login flow: %w", err)
	}
	claims, err := s.provider.Exchange(ctx, code, flow.CodeVerifier, flow.Nonce)
	if err != nil {
		return Session{}, uuid.Nil, err
	}
	identityID, err := s.store.UpsertIdentity(ctx, claims)
	if err != nil {
		return Session{}, uuid.Nil, fmt.Errorf("upsert identity: %w", err)
	}
	token := newSecret()
	if err := s.store.InsertSession(ctx, identityID, hashSecret(token), claims.AuthTime, s.timeouts.SessionIdle, s.timeouts.SessionAbsolute); err != nil {
		return Session{}, uuid.Nil, fmt.Errorf("insert session: %w", err)
	}
	return Session{Token: token, ReturnTo: flow.ReturnTo}, identityID, nil
}

// Authenticate returns the identity for a live session token and slides its idle expiry.
func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	if token == "" || len(token) > 128 {
		return Identity{}, ErrUnauthenticated
	}
	row, err := s.store.ActiveSession(ctx, hashSecret(token))
	if errors.Is(err, ErrNotFound) {
		return Identity{}, ErrUnauthenticated
	}
	if err != nil {
		return Identity{}, fmt.Errorf("get session: %w", err)
	}
	if row.NeedsTouch {
		if err := s.store.TouchSession(ctx, row.ID, s.timeouts.SessionIdle); err != nil {
			return Identity{}, fmt.Errorf("touch session: %w", err)
		}
	}
	return row.Identity, nil
}

// Logout revokes the session of identityID. Unknown or already revoked tokens are not an error.
func (s *Service) Logout(ctx context.Context, token string, identityID uuid.UUID) error {
	if token == "" || len(token) > 128 {
		return nil
	}
	if err := s.store.RevokeSession(ctx, hashSecret(token)); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return s.record(ctx, identityID, "session.sign_out", "success")
}

func (s *Service) record(ctx context.Context, identityID uuid.UUID, action, outcome string) error {
	requestID := httpx.RequestID(ctx)
	if requestID == "" {
		requestID = "internal"
	}
	if err := s.store.RecordEvent(ctx, identityID, action, outcome, requestID); err != nil {
		return fmt.Errorf("record %s event: %w", action, err)
	}
	return nil
}

// SessionMaxAge is how long the browser should keep the session cookie: the
// absolute session lifetime (the server enforces idle expiry itself).
func (s *Service) SessionMaxAge() time.Duration {
	return s.timeouts.SessionAbsolute
}
