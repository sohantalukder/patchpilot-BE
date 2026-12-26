package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
)

// Editing name and username in place (founder decision 2026-12-26, ADR-0003
// amendment 3d): each session keeps its IdP refresh token, sealed and bound
// to its row, and the console's profile dialog reads and writes the IdP's
// own-account API with a fresh access token. The token lives exactly as long
// as the session; revoking the session deletes it (migration 00031).

// Profile is what the profile dialog edits; the IdP holds it.
type Profile struct {
	FirstName string
	LastName  string
	Username  string
}

// ProfileError is the IdP refusing a change; Message is safe to show.
type ProfileError struct{ Message string }

func (e *ProfileError) Error() string { return e.Message }

// SealedToken is a refresh token sealed for one row: ID is what it's bound to.
type SealedToken struct {
	ID     uuid.UUID
	Sealed []byte
}

// ProfileProvider is the IdP side of profile editing (OIDCProvider).
type ProfileProvider interface {
	Refresh(ctx context.Context, refreshToken string) (access, refresh string, err error)
	GetProfile(ctx context.Context, access string) (Profile, error)
	UpdateProfile(ctx context.Context, access string, p Profile) error
}

// RefreshTokenStore keeps sealed refresh tokens next to sessions (customer schema).
type RefreshTokenStore interface {
	// InsertRefreshToken stores t for the session with sessionTokenHash.
	InsertRefreshToken(ctx context.Context, sessionTokenHash []byte, t SealedToken) error
	// GetRefreshToken returns a live session's token; ErrNotFound otherwise.
	GetRefreshToken(ctx context.Context, sessionTokenHash []byte) (SealedToken, error)
	UpdateRefreshToken(ctx context.Context, t SealedToken) error
	DeleteRefreshToken(ctx context.Context, id uuid.UUID) error
	// SetIdentityProfile shows a changed name and username at once, before the next sign-in.
	SetIdentityProfile(ctx context.Context, identityID uuid.UUID, displayName, username string) error
}

// ProfileEditing turns on in-place profile editing for a Service.
type ProfileEditing struct {
	Provider ProfileProvider
	Store    RefreshTokenStore
	Sealer   *sealing.Sealer
}

// EnableProfileEditing keeps each session's refresh token for profile editing.
func (s *Service) EnableProfileEditing(p ProfileEditing) { s.profiles = &p }

// ProfileEditingOn says whether the console may edit the profile in place.
func (s *Service) ProfileEditingOn() bool { return s.profiles != nil }

func (s *Service) sealRefreshToken(refresh string) SealedToken {
	if s.profiles == nil || refresh == "" {
		return SealedToken{}
	}
	id := uuid.New()
	return SealedToken{ID: id, Sealed: s.profiles.Sealer.Seal([]byte(refresh), id)}
}

func (s *Service) keepRefreshToken(ctx context.Context, sessionToken string, t SealedToken) error {
	if s.profiles == nil || t.Sealed == nil {
		return nil
	}
	if err := s.profiles.Store.InsertRefreshToken(ctx, hashSecret(sessionToken), t); err != nil {
		return fmt.Errorf("keep refresh token: %w", err)
	}
	return nil
}

// accessToken refreshes the session's IdP token and returns an access token,
// keeping the rotated refresh token. ErrProviderSessionEnded when there is
// none or the IdP refuses it, after which the session holds no token.
func (s *Service) accessToken(ctx context.Context, sessionToken string) (string, error) {
	if s.profiles == nil {
		return "", ErrActionUnavailable
	}
	t, err := s.profiles.Store.GetRefreshToken(ctx, hashSecret(sessionToken))
	if errors.Is(err, ErrNotFound) {
		return "", ErrProviderSessionEnded
	}
	if err != nil {
		return "", fmt.Errorf("get refresh token: %w", err)
	}
	plain, err := s.profiles.Sealer.Open(t.Sealed, t.ID)
	if err != nil {
		return "", fmt.Errorf("open refresh token: %w", err)
	}
	access, refresh, err := s.profiles.Provider.Refresh(ctx, string(plain))
	if errors.Is(err, ErrProviderSessionEnded) {
		return "", errors.Join(err, s.profiles.Store.DeleteRefreshToken(ctx, t.ID))
	}
	if err != nil {
		return "", err
	}
	if refresh != string(plain) {
		t.Sealed = s.profiles.Sealer.Seal([]byte(refresh), t.ID)
		if err := s.profiles.Store.UpdateRefreshToken(ctx, t); err != nil {
			return "", fmt.Errorf("update refresh token: %w", err)
		}
	}
	return access, nil
}

// Profile reads the signed-in person's name and username from the IdP.
func (s *Service) Profile(ctx context.Context, sessionToken string) (Profile, error) {
	access, err := s.accessToken(ctx, sessionToken)
	if err != nil {
		return Profile{}, err
	}
	return s.profiles.Provider.GetProfile(ctx, access)
}

// UpdateProfile changes the name and username at the IdP, shows them in
// PatchPilot at once, and records the change.
func (s *Service) UpdateProfile(ctx context.Context, sessionToken string, identityID uuid.UUID, p Profile) error {
	p = Profile{FirstName: strings.TrimSpace(p.FirstName), LastName: strings.TrimSpace(p.LastName), Username: strings.TrimSpace(p.Username)}
	if err := p.check(); err != nil {
		return err
	}
	access, err := s.accessToken(ctx, sessionToken)
	if err != nil {
		return err
	}
	if err := s.profiles.Provider.UpdateProfile(ctx, access, p); err != nil {
		return errors.Join(err, s.record(ctx, identityID, "account.profile_updated", "failure"))
	}
	name := strings.TrimSpace(p.FirstName + " " + p.LastName)
	if err := s.profiles.Store.SetIdentityProfile(ctx, identityID, truncate(name, 200), truncate(p.Username, 200)); err != nil {
		return fmt.Errorf("set identity profile: %w", err)
	}
	return s.record(ctx, identityID, "account.profile_updated", "success")
}

// check refuses what no IdP should be sent; the IdP applies its own rules after.
func (p Profile) check() error {
	if p.Username == "" {
		return &ProfileError{Message: "Enter a username."}
	}
	for _, f := range []string{p.FirstName, p.LastName, p.Username} {
		if utf8.RuneCountInString(f) > 255 || strings.ContainsFunc(f, unicode.IsControl) {
			return &ProfileError{Message: "Names and usernames are up to 255 characters, without control characters."}
		}
	}
	return nil
}
