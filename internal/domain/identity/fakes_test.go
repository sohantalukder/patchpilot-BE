package identity

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// memStore is an in-memory Store and EmailCodeStore for service tests; the
// integration tests cover the real SQL.
type memStore struct {
	mu       sync.Mutex
	flows    map[string]LoginFlow
	sessions map[string]time.Time // token hash -> auth_time
	pending  map[string]*memPending
	events   []string
	codeOff  bool
}

type memPending struct {
	PendingLogin
	id                    uuid.UUID
	codeExpires, lastSent time.Time
	attempts, sends       int
}

func newMemStore() *memStore {
	return &memStore{flows: map[string]LoginFlow{}, sessions: map[string]time.Time{}, pending: map[string]*memPending{}}
}

func (m *memStore) DeleteExpiredLoginFlows(context.Context) error { return nil }
func (m *memStore) InsertLoginFlow(_ context.Context, f LoginFlow, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flows[string(f.StateHash)] = f
	return nil
}
func (m *memStore) TakeLoginFlow(_ context.Context, h []byte) (LoginFlow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flows[string(h)]
	if !ok {
		return LoginFlow{}, ErrNotFound
	}
	delete(m.flows, string(h))
	return f, nil
}
func (m *memStore) UpsertIdentity(context.Context, Claims) (uuid.UUID, error) {
	return uuid.MustParse("00000000-0000-0000-0000-000000000001"), nil
}
func (m *memStore) InsertSession(_ context.Context, _ uuid.UUID, h []byte, at time.Time, _, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[string(h)] = at
	return nil
}
func (m *memStore) ActiveSession(context.Context, []byte) (ActiveSession, error) {
	return ActiveSession{}, ErrNotFound
}
func (m *memStore) TouchSession(context.Context, uuid.UUID, time.Duration) error { return nil }
func (m *memStore) RevokeSession(context.Context, []byte) error                  { return nil }
func (m *memStore) RevokeIdentitySessions(context.Context, uuid.UUID) error      { return nil }
func (m *memStore) RevokeSubjectSessions(context.Context, string, string) (uuid.UUID, error) {
	return uuid.Nil, ErrNotFound
}
func (m *memStore) RecordEvent(_ context.Context, _ uuid.UUID, action, outcome, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, action+":"+outcome)
	return nil
}

func (m *memStore) DeleteExpiredPendingLogins(context.Context) error { return nil }
func (m *memStore) InsertPendingLogin(_ context.Context, p PendingLogin, codeTTL, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending[string(p.TokenHash)] = &memPending{PendingLogin: p, id: uuid.New(), codeExpires: time.Now().Add(codeTTL), lastSent: time.Now(), sends: 1}
	return nil
}
func (m *memStore) AttemptPendingLogin(_ context.Context, h []byte, max int) (PendingAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[string(h)]
	if !ok || p.attempts >= max {
		return PendingAttempt{}, ErrNotFound
	}
	p.attempts++
	return PendingAttempt{ID: p.id, IdentityID: p.IdentityID, AuthTime: p.AuthTime, ReturnTo: p.ReturnTo, CodeHash: p.CodeHash, CodeLive: time.Now().Before(p.codeExpires), Attempts: p.attempts, RefreshToken: p.RefreshToken}, nil
}
func (m *memStore) DeletePendingLogin(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, p := range m.pending {
		if p.id == id {
			delete(m.pending, k)
		}
	}
	return nil
}
func (m *memStore) ResendPendingLoginCode(_ context.Context, h, code []byte, ttl time.Duration, maxSends int, gap time.Duration) (uuid.UUID, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[string(h)]
	if !ok || p.sends >= maxSends || time.Since(p.lastSent) < gap {
		return uuid.Nil, "", ErrNotFound
	}
	p.CodeHash, p.sends, p.attempts, p.lastSent, p.codeExpires = code, p.sends+1, 0, time.Now(), time.Now().Add(ttl)
	return p.IdentityID, "dev@example.test", nil
}
func (m *memStore) GetPendingLogin(_ context.Context, h []byte, gap time.Duration) (PendingInfo, int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[string(h)]
	if !ok {
		return PendingInfo{}, 0, 0, ErrNotFound
	}
	return PendingInfo{Email: "dev@example.test", CodeExpires: p.codeExpires, ResendAt: p.lastSent.Add(gap)}, p.sends, p.attempts, nil
}

func (m *memStore) EmailCodeOff(context.Context, uuid.UUID) (bool, error) { return m.codeOff, nil }
func (m *memStore) SetEmailCodeOff(_ context.Context, _ uuid.UUID, off bool) error {
	m.codeOff = off
	return nil
}

// stubProvider answers every code with fixed claims.
type stubProvider struct{ claims Claims }

func (p stubProvider) AuthCodeURL(_ context.Context, state, _, _ string, _ LoginMode) (string, error) {
	return "https://idp.test/auth?state=" + state, nil
}
func (p stubProvider) Exchange(context.Context, string, string, string) (Claims, error) {
	return p.claims, nil
}
func (p stubProvider) VerifyLogoutToken(context.Context, string) (string, string, error) {
	return "", "", ErrInvalidLogout
}

// capturedCodes is a CodeSender that keeps what it would have emailed.
type capturedCodes struct {
	mu    sync.Mutex
	codes []string
	fail  bool
}

func (c *capturedCodes) SendSignInCode(_ context.Context, _, code string, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail {
		return context.DeadlineExceeded
	}
	c.codes = append(c.codes, code)
	return nil
}

func (c *capturedCodes) last() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.codes[len(c.codes)-1]
}
