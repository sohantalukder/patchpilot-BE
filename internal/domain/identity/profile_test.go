package identity

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
)

// memTokens is a RefreshTokenStore over memStore's sessions.
type memTokens struct {
	mu      sync.Mutex
	tokens  map[string]SealedToken // session token hash -> token
	profile [2]string
}

func (m *memTokens) InsertRefreshToken(_ context.Context, h []byte, t SealedToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[string(h)] = t
	return nil
}
func (m *memTokens) GetRefreshToken(_ context.Context, h []byte) (SealedToken, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[string(h)]
	if !ok {
		return SealedToken{}, ErrNotFound
	}
	return t, nil
}
func (m *memTokens) UpdateRefreshToken(_ context.Context, t SealedToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.tokens {
		if v.ID == t.ID {
			m.tokens[k] = t
		}
	}
	return nil
}
func (m *memTokens) DeleteRefreshToken(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.tokens {
		if v.ID == id {
			delete(m.tokens, k)
		}
	}
	return nil
}
func (m *memTokens) SetIdentityProfile(_ context.Context, _ uuid.UUID, name, username string) error {
	m.profile = [2]string{name, username}
	return nil
}

// profileIdP rotates refresh tokens r1 -> r2 -> ... and keeps one profile.
type profileIdP struct {
	valid   string
	n       int
	profile Profile
	refuse  error
}

func (f *profileIdP) Refresh(_ context.Context, rt string) (string, string, error) {
	if rt != f.valid {
		return "", "", ErrProviderSessionEnded
	}
	f.n++
	f.valid = rt + "+"
	return "access", f.valid, nil
}
func (f *profileIdP) GetProfile(_ context.Context, access string) (Profile, error) {
	if access != "access" {
		return Profile{}, ErrProviderSessionEnded
	}
	return f.profile, nil
}
func (f *profileIdP) UpdateProfile(_ context.Context, _ string, p Profile) error {
	if f.refuse != nil {
		return f.refuse
	}
	f.profile = p
	return nil
}

func profileService(t *testing.T, codes bool) (*Service, *memStore, *memTokens, *profileIdP, *capturedCodes) {
	t.Helper()
	store, tokens, sent := newMemStore(), &memTokens{tokens: map[string]SealedToken{}}, &capturedCodes{}
	idp := &profileIdP{valid: "r1", profile: Profile{FirstName: "Dev", LastName: "Customer", Username: "dev"}}
	svc := NewService(store, stubProvider{Claims{Email: "dev@example.test", AuthTime: authTime, RefreshToken: "r1"}}, CustomerTimeouts)
	sealer, err := sealing.New("idp-refresh-token-key-for-tests-only-000", "test")
	if err != nil {
		t.Fatal(err)
	}
	svc.EnableProfileEditing(ProfileEditing{Provider: idp, Store: tokens, Sealer: sealer})
	if codes {
		svc.RequireEmailCodes(EmailCodes{Store: store, Sender: sent})
	}
	return svc, store, tokens, idp, sent
}

func TestProfileEditingUsesTheSessionsSealedRefreshToken(t *testing.T) {
	svc, store, tokens, idp, _ := profileService(t, false)
	ctx := context.Background()
	s := signInWith(t, svc)
	stored := tokens.tokens[string(hashSecret(s.Token))]
	if stored.Sealed == nil || bytes.Contains(stored.Sealed, []byte("r1")) {
		t.Fatalf("stored token %q: want sealed, never plain", stored.Sealed)
	}
	p, err := svc.Profile(ctx, s.Token)
	if err != nil || p.Username != "dev" {
		t.Fatalf("Profile = %+v, %v", p, err)
	}
	if err := svc.UpdateProfile(ctx, s.Token, uuid.Nil, Profile{FirstName: " Ana ", LastName: "Lee", Username: "ana"}); err != nil {
		t.Fatal(err)
	}
	if idp.n != 2 || idp.profile.FirstName != "Ana" || tokens.profile != [2]string{"Ana Lee", "ana"} {
		t.Fatalf("refreshes %d, idp %+v, shown %v", idp.n, idp.profile, tokens.profile)
	}
	if store.events[len(store.events)-1] != "account.profile_updated:success" {
		t.Fatalf("events %v", store.events)
	}
}

func TestAnEndedProviderSessionDropsTheToken(t *testing.T) {
	svc, _, tokens, idp, _ := profileService(t, false)
	s := signInWith(t, svc)
	idp.valid = "revoked at the IdP"
	if _, err := svc.Profile(context.Background(), s.Token); !errors.Is(err, ErrProviderSessionEnded) {
		t.Fatalf("err = %v, want ErrProviderSessionEnded", err)
	}
	if len(tokens.tokens) != 0 {
		t.Fatal("token kept after the IdP refused it")
	}
	if _, err := svc.Profile(context.Background(), "no-such-session"); !errors.Is(err, ErrProviderSessionEnded) {
		t.Fatalf("unknown session: %v", err)
	}
}

func TestTheRefreshTokenWaitsForTheEmailCode(t *testing.T) {
	svc, _, tokens, _, sent := profileService(t, true)
	s := signInWith(t, svc)
	if !s.Pending || len(tokens.tokens) != 0 {
		t.Fatalf("pending %v, tokens %d: want none before the code", s.Pending, len(tokens.tokens))
	}
	done, _, err := svc.VerifyEmailCode(context.Background(), s.Token, sent.last())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Profile(context.Background(), done.Token); err != nil {
		t.Fatalf("profile after the code: %v", err)
	}
}

func TestProfileRefusals(t *testing.T) {
	svc, _, _, idp, _ := profileService(t, false)
	s := signInWith(t, svc)
	var pe *ProfileError
	for _, p := range []Profile{{Username: " "}, {Username: "a\x00b"}} {
		if err := svc.UpdateProfile(context.Background(), s.Token, uuid.Nil, p); !errors.As(err, &pe) {
			t.Errorf("%+v: err = %v, want a ProfileError", p, err)
		}
	}
	idp.refuse = &ProfileError{Message: "That username is taken."}
	if err := svc.UpdateProfile(context.Background(), s.Token, uuid.Nil, Profile{Username: "taken"}); !errors.As(err, &pe) || pe.Message != "That username is taken." {
		t.Fatalf("err = %v", err)
	}
}
