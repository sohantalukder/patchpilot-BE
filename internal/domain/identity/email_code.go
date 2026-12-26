package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
)

// Email one-time codes (founder decision 2026-12-26, ADR-0003 amendment):
// every customer sign-in that proved no second factor at the IdP waits as a
// pending sign-in until the person enters a 6-digit code PatchPilot emailed
// to their verified address. Only the session that follows is a session.
const (
	codeTTL     = 10 * time.Minute
	pendingTTL  = 15 * time.Minute
	maxAttempts = 5
	maxSends    = 4 // the first code and three resends
	resendGap   = 30 * time.Second
	codeDigits  = 6
)

// Errors the transport turns into answers. Their text is safe to show.
var (
	ErrCodeWrong       = errors.New("that code isn't right")
	ErrCodeExpired     = errors.New("that code has expired; send a new one")
	ErrPendingGone     = errors.New("this sign-in has ended; sign in again")
	ErrResendTooSoon   = errors.New("wait a moment before asking for another code, or sign in again after three")
	ErrNoVerifiedEmail = errors.New("confirm your email address at your sign-in provider first, then sign in again")
	ErrCodeNotSent     = errors.New("the code couldn't be sent; try sending it again")
	ErrCodesOff        = errors.New("sign-in codes are off on this server")
	ErrRecentSignIn    = errors.New("sign in again with a second factor to turn off the sign-in code")
)

// turnOffWindow is how recent a second-factor sign-in must be to turn the code off.
const turnOffWindow = 10 * time.Minute

// PendingLogin is a sign-in waiting for its email code.
type PendingLogin struct {
	TokenHash  []byte
	IdentityID uuid.UUID
	AuthTime   time.Time
	ReturnTo   string
	CodeHash   []byte
	// RefreshToken waits here, sealed, until the code is entered (profile.go).
	RefreshToken SealedToken
}

// PendingAttempt is what checking one code needs.
type PendingAttempt struct {
	ID         uuid.UUID
	IdentityID uuid.UUID
	AuthTime   time.Time
	ReturnTo   string
	CodeHash   []byte
	CodeLive   bool
	Attempts   int
	// RefreshToken is the sealed IdP refresh token the sign-in brought, if any.
	RefreshToken SealedToken
}

// PendingInfo describes a pending sign-in to the person waiting on it.
type PendingInfo struct {
	Email        string
	CodeExpires  time.Time
	ResendAt     time.Time
	ResendsLeft  int
	AttemptsLeft int
}

// EmailCodeStore keeps pending sign-ins (customer schema only).
type EmailCodeStore interface {
	DeleteExpiredPendingLogins(ctx context.Context) error
	InsertPendingLogin(ctx context.Context, p PendingLogin, codeTTL, ttl time.Duration) error
	// AttemptPendingLogin counts an attempt; ErrNotFound once expired or out of attempts.
	AttemptPendingLogin(ctx context.Context, tokenHash []byte, maxAttempts int) (PendingAttempt, error)
	DeletePendingLogin(ctx context.Context, id uuid.UUID) error
	// ResendPendingLoginCode swaps in a new code; ErrNotFound when it may not.
	ResendPendingLoginCode(ctx context.Context, tokenHash, codeHash []byte, codeTTL time.Duration, maxSends int, gap time.Duration) (identityID uuid.UUID, email string, err error)
	GetPendingLogin(ctx context.Context, tokenHash []byte, gap time.Duration) (PendingInfo, int, int, error)
	EmailCodeOff(ctx context.Context, identityID uuid.UUID) (bool, error)
	SetEmailCodeOff(ctx context.Context, identityID uuid.UUID, off bool) error
}

// CodeSender emails a sign-in code to one address.
type CodeSender interface {
	SendSignInCode(ctx context.Context, to, code string, ttl time.Duration) error
}

// EmailCodes turns on email codes for a Service.
type EmailCodes struct {
	Store  EmailCodeStore
	Sender CodeSender
}

// RequireEmailCodes makes every sign-in without an IdP second factor wait for an emailed code.
func (s *Service) RequireEmailCodes(c EmailCodes) { s.codes = &c }

// EmailCodesRequired says whether sign-ins wait for an emailed code.
func (s *Service) EmailCodesRequired() bool { return s.codes != nil }

// needsEmailCode says whether this sign-in waits for an emailed code: codes
// are on, the IdP proved no second factor, and either the flow is a step-up
// or the person hasn't turned the code off.
func (s *Service) needsEmailCode(ctx context.Context, identityID uuid.UUID, c Claims, flow LoginFlow) (bool, error) {
	if s.codes == nil || c.TwoFactor {
		return false, nil
	}
	if flow.StepUp {
		return true, nil
	}
	off, err := s.codes.Store.EmailCodeOff(ctx, identityID)
	if err != nil {
		return false, fmt.Errorf("read sign-in code choice: %w", err)
	}
	return !off, nil
}

// SetEmailCode turns the emailed code on or off for who's ordinary sign-ins.
// Turning it off weakens sign-in, so it needs a recent sign-in that proved a
// second factor (a session's auth_time is set only then when step-up needs
// two-factor); turning it on needs nothing.
func (s *Service) SetEmailCode(ctx context.Context, who Identity, on bool) error {
	if s.codes == nil {
		return ErrCodesOff
	}
	if !on && (who.AuthTime.IsZero() || time.Since(who.AuthTime) > turnOffWindow) {
		return ErrRecentSignIn
	}
	if err := s.codes.Store.SetEmailCodeOff(ctx, who.ID, !on); err != nil {
		return fmt.Errorf("set sign-in code choice: %w", err)
	}
	action := "account.email_code_on"
	if !on {
		action = "account.email_code_off"
	}
	return s.record(ctx, who.ID, action, "success")
}

func (s *Service) startEmailCode(ctx context.Context, identityID uuid.UUID, c Claims, returnTo string) (Session, error) {
	if c.Email == "" {
		return Session{}, fmt.Errorf("%w: %w", ErrInvalidLogin, ErrNoVerifiedEmail)
	}
	if err := s.codes.Store.DeleteExpiredPendingLogins(ctx); err != nil {
		return Session{}, fmt.Errorf("delete expired pending sign-ins: %w", err)
	}
	token, code := newSecret(), newCode()
	p := PendingLogin{TokenHash: hashSecret(token), IdentityID: identityID, AuthTime: c.AuthTime, ReturnTo: returnTo, CodeHash: codeHash(token, code), RefreshToken: s.sealRefreshToken(c.RefreshToken)}
	if err := s.codes.Store.InsertPendingLogin(ctx, p, codeTTL, pendingTTL); err != nil {
		return Session{}, fmt.Errorf("insert pending sign-in: %w", err)
	}
	if err := s.codes.Sender.SendSignInCode(ctx, c.Email, code, codeTTL); err != nil {
		// The pending sign-in stays; the page offers to send the code again.
		_ = s.record(ctx, identityID, "session.email_code_sent", "failure")
		return Session{Token: token, ReturnTo: returnTo, Pending: true}, nil
	}
	return Session{Token: token, ReturnTo: returnTo, Pending: true}, s.record(ctx, identityID, "session.email_code_sent", "success")
}

// VerifyEmailCode checks the code for a pending sign-in and, when it's right,
// replaces the pending sign-in with a session. Wrong codes count; after
// maxAttempts the pending sign-in ends and the person signs in again.
func (s *Service) VerifyEmailCode(ctx context.Context, pendingToken, code string) (Session, int, error) {
	if s.codes == nil || pendingToken == "" || len(pendingToken) > 128 {
		return Session{}, 0, ErrPendingGone
	}
	a, err := s.codes.Store.AttemptPendingLogin(ctx, hashSecret(pendingToken), maxAttempts)
	if errors.Is(err, ErrNotFound) {
		return Session{}, 0, ErrPendingGone
	}
	if err != nil {
		return Session{}, 0, fmt.Errorf("attempt pending sign-in: %w", err)
	}
	left := maxAttempts - a.Attempts
	if len(code) != codeDigits || subtle.ConstantTimeCompare(codeHash(pendingToken, code), a.CodeHash) != 1 {
		err = errors.Join(ErrCodeWrong, s.record(ctx, a.IdentityID, "session.email_code_verified", "failure"))
		return Session{}, left, err
	}
	if !a.CodeLive {
		return Session{}, left, ErrCodeExpired
	}
	if err := s.codes.Store.DeletePendingLogin(ctx, a.ID); err != nil {
		return Session{}, 0, fmt.Errorf("delete pending sign-in: %w", err)
	}
	// The emailed code is the second factor, so step-up keeps the IdP's auth_time.
	token, err := s.issueSession(ctx, a.IdentityID, a.AuthTime)
	if err != nil {
		return Session{}, 0, err
	}
	if err := s.keepRefreshToken(ctx, token, a.RefreshToken); err != nil {
		return Session{}, 0, err
	}
	if err := s.record(ctx, a.IdentityID, "session.sign_in", "success"); err != nil {
		return Session{}, 0, err
	}
	return Session{Token: token, ReturnTo: a.ReturnTo}, left, nil
}

// ResendEmailCode sends a new code for a pending sign-in, at most three
// times and not more often than every 30 seconds. The old code stops working.
func (s *Service) ResendEmailCode(ctx context.Context, pendingToken string) error {
	if s.codes == nil || pendingToken == "" || len(pendingToken) > 128 {
		return ErrPendingGone
	}
	code := newCode()
	identityID, email, err := s.codes.Store.ResendPendingLoginCode(ctx, hashSecret(pendingToken), codeHash(pendingToken, code), codeTTL, maxSends, resendGap)
	if errors.Is(err, ErrNotFound) {
		if _, gerr := s.PendingEmailCode(ctx, pendingToken); gerr != nil {
			return ErrPendingGone
		}
		return ErrResendTooSoon
	}
	if err != nil {
		return fmt.Errorf("resend code: %w", err)
	}
	if err := s.codes.Sender.SendSignInCode(ctx, email, code, codeTTL); err != nil {
		_ = s.record(ctx, identityID, "session.email_code_sent", "failure")
		return fmt.Errorf("%w: %v", ErrCodeNotSent, err)
	}
	return s.record(ctx, identityID, "session.email_code_sent", "success")
}

// PendingEmailCode describes a pending sign-in: where the code went (masked)
// and when another may be sent.
func (s *Service) PendingEmailCode(ctx context.Context, pendingToken string) (PendingInfo, error) {
	if s.codes == nil || pendingToken == "" || len(pendingToken) > 128 {
		return PendingInfo{}, ErrPendingGone
	}
	info, sends, attempts, err := s.codes.Store.GetPendingLogin(ctx, hashSecret(pendingToken), resendGap)
	if errors.Is(err, ErrNotFound) {
		return PendingInfo{}, ErrPendingGone
	}
	if err != nil {
		return PendingInfo{}, fmt.Errorf("get pending sign-in: %w", err)
	}
	info.Email = MaskEmail(info.Email)
	info.ResendsLeft = max(0, maxSends-sends)
	info.AttemptsLeft = max(0, maxAttempts-attempts)
	return info, nil
}

// PendingMaxAge is how long the browser keeps the pending sign-in cookie.
func (s *Service) PendingMaxAge() time.Duration { return pendingTTL }

// newCode is a uniformly random 6-digit code.
func newCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// codeHash binds a code to its pending sign-in's secret token, so a stored
// hash can't be brute-forced without the token, which only the browser has.
func codeHash(token, code string) []byte {
	sum := sha256.Sum256([]byte(token + ":" + code))
	return sum[:]
}

// MaskEmail shows enough of an address to recognise it: "d•••@example.test".
func MaskEmail(email string) string {
	for i := 0; i < len(email); i++ {
		if email[i] == '@' && i > 0 {
			return email[:1] + "•••" + email[i:]
		}
	}
	return "your email"
}
