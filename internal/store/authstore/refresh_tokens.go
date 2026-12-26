package authstore

// Hand-written, not generated: adapts the refresh token queries to identity.RefreshTokenStore.

import (
	"context"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

var _ identity.RefreshTokenStore = IdentityStore{}

func (s IdentityStore) InsertRefreshToken(ctx context.Context, sessionTokenHash []byte, t identity.SealedToken) error {
	return s.q.InsertRefreshToken(ctx, InsertRefreshTokenParams{ID: t.ID, Sealed: t.Sealed, SessionTokenHash: sessionTokenHash})
}

func (s IdentityStore) GetRefreshToken(ctx context.Context, sessionTokenHash []byte) (identity.SealedToken, error) {
	r, err := s.q.GetRefreshToken(ctx, sessionTokenHash)
	if err != nil {
		return identity.SealedToken{}, notFound(err)
	}
	return identity.SealedToken{ID: r.ID, Sealed: r.Sealed}, nil
}

func (s IdentityStore) UpdateRefreshToken(ctx context.Context, t identity.SealedToken) error {
	return s.q.UpdateRefreshToken(ctx, UpdateRefreshTokenParams{ID: t.ID, Sealed: t.Sealed})
}

func (s IdentityStore) DeleteRefreshToken(ctx context.Context, id uuid.UUID) error {
	return s.q.DeleteRefreshToken(ctx, id)
}

func (s IdentityStore) SetIdentityProfile(ctx context.Context, identityID uuid.UUID, displayName, username string) error {
	return s.q.SetIdentityProfile(ctx, SetIdentityProfileParams{ID: identityID, DisplayName: displayName, Username: username})
}
