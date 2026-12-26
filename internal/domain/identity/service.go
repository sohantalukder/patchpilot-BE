package identity

import (
	"context"
	"crypto/subtle"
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
	// stepUpNeedsSecondFactor: a session keeps its auth_time (what step-up
	// checks read) only if its sign-in proved a second factor.
	stepUpNeedsSecondFactor bool
	// codes, when set, make every sign-in without an IdP second factor wait
	// for a code sent by email (email_code.go).
	codes *EmailCodes
	// profiles, when set, keep each session's IdP refresh token so the
	// console edits name and username in place (profile.go).
	profiles *ProfileEditing
}

// SetStepUpNeedsSecondFactor makes approvals, exports and other step-up
// actions need a sign-in that proved a second factor (OIDC_STEPUP_REQUIRE_2FA).
func (s *Service) SetStepUpNeedsSecondFactor(on bool) { s.stepUpNeedsSecondFactor = on }

// NewService wires the service to its store and IdP.
func NewService(store Store, provider Provider, timeouts Timeouts) *Service {
	return &Service{store: store, provider: provider, timeouts: timeouts}
}

// StartLogin records a single-use login flow and returns the IdP URL to send
// the browser to and the flow's state, which the transport binds to the
// browser. mode says whether it is a step-up or a two-factor setup.
func (s *Service) StartLogin(ctx context.Context, returnTo string, mode LoginMode) (authURL, state string, err error) {
	state, nonce, verifier := newSecret(), newSecret(), oauth2.GenerateVerifier()
	authURL, err = s.provider.AuthCodeURL(ctx, state, nonce, verifier, mode)
	if err != nil {
		return "", "", err
	}
	if err := s.store.DeleteExpiredLoginFlows(ctx); err != nil {
		return "", "", fmt.Errorf("delete expired login flows: %w", err)
	}
	flow := LoginFlow{StateHash: hashSecret(state), CodeVerifier: verifier, Nonce: nonce, ReturnTo: SafeReturnTo(returnTo),
		StepUp: mode == LoginReauth || mode == LoginTwoFactorSetup}
	if err := s.store.InsertLoginFlow(ctx, flow, s.timeouts.LoginFlow); err != nil {
		return "", "", fmt.Errorf("insert login flow: %w", err)
	}
	return authURL, state, nil
}

// Session is a newly issued session token and where to send the browser next.
// When Pending is set, Token is a pending sign-in waiting for its email code,
// not a session (email_code.go).
type Session struct {
	Token    string
	ReturnTo string
	Pending  bool
}

// Callback is what the browser brought back from the IdP.
type Callback struct {
	State, Code string
	// BoundState is the state from the browser's login cookie; it must equal
	// State, so a callback started in another browser is refused (login CSRF).
	BoundState string
	// Previous is the session token the browser already held ("" if none). It
	// is revoked, so a step-up or new sign-in never leaves an older session alive.
	Previous string
}

// CompleteLogin consumes the flow for the callback's state, verifies the IdP's
// answer and issues a session. Rejected sign-ins and new sessions are recorded as events.
func (s *Service) CompleteLogin(ctx context.Context, cb Callback) (Session, error) {
	var (
		session    Session
		identityID uuid.UUID
		err        error
	)
	if cb.BoundState == "" || subtle.ConstantTimeCompare([]byte(cb.BoundState), []byte(cb.State)) != 1 {
		err = fmt.Errorf("%w: state not bound to this browser", ErrInvalidLogin)
	} else {
		session, identityID, err = s.completeLogin(ctx, cb.State, cb.Code)
	}
	if err == nil && cb.Previous != "" && len(cb.Previous) <= 128 {
		if rerr := s.store.RevokeSession(ctx, hashSecret(cb.Previous)); rerr != nil {
			err = fmt.Errorf("revoke previous session: %w", rerr)
		}
	}
	switch {
	case err == nil && !session.Pending:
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
	needCode, err := s.needsEmailCode(ctx, identityID, claims, flow)
	if err != nil {
		return Session{}, uuid.Nil, err
	}
	if needCode {
		session, err := s.startEmailCode(ctx, identityID, claims, flow.ReturnTo)
		return session, identityID, err
	}
	authTime := claims.AuthTime
	if s.stepUpNeedsSecondFactor && !claims.TwoFactor {
		authTime = time.Time{}
	}
	token, err := s.issueSession(ctx, identityID, authTime)
	if err != nil {
		return Session{}, uuid.Nil, err
	}
	if err := s.keepRefreshToken(ctx, token, s.sealRefreshToken(claims.RefreshToken)); err != nil {
		return Session{}, uuid.Nil, err
	}
	return Session{Token: token, ReturnTo: flow.ReturnTo}, identityID, nil
}

// issueSession stores a new session and returns its token.
func (s *Service) issueSession(ctx context.Context, identityID uuid.UUID, authTime time.Time) (string, error) {
	token := newSecret()
	if err := s.store.InsertSession(ctx, identityID, hashSecret(token), authTime, s.timeouts.SessionIdle, s.timeouts.SessionAbsolute); err != nil {
		return "", fmt.Errorf("insert session: %w", err)
	}
	return token, nil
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

// LogoutEverywhere ends every session of identityID, the current one included.
func (s *Service) LogoutEverywhere(ctx context.Context, identityID uuid.UUID) error {
	if err := s.store.RevokeIdentitySessions(ctx, identityID); err != nil {
		return fmt.Errorf("revoke identity sessions: %w", err)
	}
	return s.record(ctx, identityID, "session.sign_out_all", "success")
}

// BackchannelLogout handles an OIDC back-channel logout token from the IdP: it
// verifies the token and ends every session of the identity it names, so
// disabling or signing a person out at the IdP reaches PatchPilot at once. An
// identity PatchPilot never saw is not an error. A replayed token can only end
// sessions again, and the provider refuses tokens older than a few minutes.
func (s *Service) BackchannelLogout(ctx context.Context, rawToken string) error {
	if rawToken == "" || len(rawToken) > 16<<10 {
		return ErrInvalidLogout
	}
	issuer, subject, err := s.provider.VerifyLogoutToken(ctx, rawToken)
	if err != nil {
		return err
	}
	identityID, err := s.store.RevokeSubjectSessions(ctx, issuer, subject)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("revoke subject sessions: %w", err)
	}
	return s.record(ctx, identityID, "session.backchannel_logout", "success")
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

// LoginFlowMaxAge is how long the browser keeps the login binding cookie.
func (s *Service) LoginFlowMaxAge() time.Duration {
	return s.timeouts.LoginFlow
}

// SessionMaxAge is how long the browser should keep the session cookie: the
// absolute session lifetime (the server enforces idle expiry itself).
func (s *Service) SessionMaxAge() time.Duration {
	return s.timeouts.SessionAbsolute
}
