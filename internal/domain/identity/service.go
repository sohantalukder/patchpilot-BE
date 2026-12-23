package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

// Service runs the login flow and session lifecycle.
type Service struct {
	store    *authstore.Queries
	provider Provider
	timeouts Timeouts
}

// NewService wires the service to its store and IdP.
func NewService(store *authstore.Queries, provider Provider, timeouts Timeouts) *Service {
	return &Service{store: store, provider: provider, timeouts: timeouts}
}

// StartLogin records a single-use login flow and returns the IdP URL to send the browser to.
func (s *Service) StartLogin(ctx context.Context, returnTo string) (string, error) {
	state, nonce, verifier := newSecret(), newSecret(), oauth2.GenerateVerifier()
	authURL, err := s.provider.AuthCodeURL(ctx, state, nonce, verifier)
	if err != nil {
		return "", err
	}
	if err := s.store.DeleteExpiredLoginFlows(ctx); err != nil {
		return "", fmt.Errorf("delete expired login flows: %w", err)
	}
	err = s.store.InsertLoginFlow(ctx, authstore.InsertLoginFlowParams{
		StateHash:    hashSecret(state),
		CodeVerifier: verifier,
		Nonce:        nonce,
		ReturnTo:     SafeReturnTo(returnTo),
		TtlSeconds:   s.timeouts.LoginFlow.Seconds(),
	})
	if err != nil {
		return "", fmt.Errorf("insert login flow: %w", err)
	}
	return authURL, nil
}

// Session is a newly issued session token and where to send the browser next.
type Session struct {
	Token    string
	ReturnTo string
}

// CompleteLogin consumes the flow for state, verifies the IdP's answer and issues a session.
func (s *Service) CompleteLogin(ctx context.Context, state, code string) (Session, error) {
	if state == "" || code == "" || len(state) > 128 || len(code) > 4096 {
		return Session{}, ErrInvalidLogin
	}
	flow, err := s.store.TakeLoginFlow(ctx, hashSecret(state))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, fmt.Errorf("%w: unknown, used or expired state", ErrInvalidLogin)
	}
	if err != nil {
		return Session{}, fmt.Errorf("take login flow: %w", err)
	}
	claims, err := s.provider.Exchange(ctx, code, flow.CodeVerifier, flow.Nonce)
	if err != nil {
		return Session{}, err
	}
	identityID, err := s.store.UpsertIdentity(ctx, authstore.UpsertIdentityParams{
		Issuer: claims.Issuer, Subject: claims.Subject, Email: claims.Email, DisplayName: claims.Name,
	})
	if err != nil {
		return Session{}, fmt.Errorf("upsert identity: %w", err)
	}
	token := newSecret()
	err = s.store.InsertSession(ctx, authstore.InsertSessionParams{
		IdentityID:      identityID,
		TokenHash:       hashSecret(token),
		IdleSeconds:     s.timeouts.SessionIdle.Seconds(),
		AbsoluteSeconds: s.timeouts.SessionAbsolute.Seconds(),
	})
	if err != nil {
		return Session{}, fmt.Errorf("insert session: %w", err)
	}
	return Session{Token: token, ReturnTo: flow.ReturnTo}, nil
}

// Authenticate returns the identity for a live session token and slides its idle expiry.
func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	if token == "" || len(token) > 128 {
		return Identity{}, ErrUnauthenticated
	}
	row, err := s.store.GetActiveSession(ctx, hashSecret(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrUnauthenticated
	}
	if err != nil {
		return Identity{}, fmt.Errorf("get session: %w", err)
	}
	if row.NeedsTouch {
		err := s.store.TouchSession(ctx, authstore.TouchSessionParams{ID: row.ID, IdleSeconds: s.timeouts.SessionIdle.Seconds()})
		if err != nil {
			return Identity{}, fmt.Errorf("touch session: %w", err)
		}
	}
	return Identity{ID: row.IdentityID, Email: row.Email, DisplayName: row.DisplayName}, nil
}

// Logout revokes the session. Unknown or already revoked tokens are not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" || len(token) > 128 {
		return nil
	}
	if err := s.store.RevokeSession(ctx, hashSecret(token)); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// SessionMaxAge is how long the browser should keep the session cookie: the
// absolute session lifetime (the server enforces idle expiry itself).
func (s *Service) SessionMaxAge() time.Duration {
	return s.timeouts.SessionAbsolute
}
