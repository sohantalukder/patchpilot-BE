package authstore

// Hand-written, not generated: adapts the pending sign-in queries to identity.EmailCodeStore.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

var _ identity.EmailCodeStore = IdentityStore{}

func (s IdentityStore) DeleteExpiredPendingLogins(ctx context.Context) error {
	return s.q.DeleteExpiredPendingLogins(ctx)
}

func (s IdentityStore) InsertPendingLogin(ctx context.Context, p identity.PendingLogin, codeTTL, ttl time.Duration) error {
	_, err := s.q.InsertPendingLogin(ctx, InsertPendingLoginParams{
		TokenHash: p.TokenHash, IdentityID: p.IdentityID, AuthTime: pgtype.Timestamptz{Time: p.AuthTime, Valid: !p.AuthTime.IsZero()},
		ReturnTo: p.ReturnTo, CodeHash: p.CodeHash, CodeTtlSeconds: codeTTL.Seconds(), TtlSeconds: ttl.Seconds(),
		RefreshTokenID: uuid.NullUUID{UUID: p.RefreshToken.ID, Valid: p.RefreshToken.Sealed != nil}, RefreshTokenSealed: p.RefreshToken.Sealed,
	})
	return err
}

func (s IdentityStore) AttemptPendingLogin(ctx context.Context, tokenHash []byte, maxAttempts int) (identity.PendingAttempt, error) {
	r, err := s.q.AttemptPendingLogin(ctx, AttemptPendingLoginParams{TokenHash: tokenHash, MaxAttempts: int32(maxAttempts)})
	if err != nil {
		return identity.PendingAttempt{}, notFound(err)
	}
	return identity.PendingAttempt{
		ID: r.ID, IdentityID: r.IdentityID, AuthTime: r.AuthTime.Time, ReturnTo: r.ReturnTo,
		CodeHash: r.CodeHash, CodeLive: r.CodeLive, Attempts: int(r.Attempts),
		RefreshToken: identity.SealedToken{ID: r.RefreshTokenID.UUID, Sealed: r.RefreshTokenSealed},
	}, nil
}

func (s IdentityStore) DeletePendingLogin(ctx context.Context, id uuid.UUID) error {
	return s.q.DeletePendingLogin(ctx, id)
}

func (s IdentityStore) ResendPendingLoginCode(ctx context.Context, tokenHash, codeHash []byte, codeTTL time.Duration, maxSends int, gap time.Duration) (uuid.UUID, string, error) {
	r, err := s.q.ResendPendingLoginCode(ctx, ResendPendingLoginCodeParams{
		CodeHash: codeHash, CodeTtlSeconds: codeTTL.Seconds(), TokenHash: tokenHash, MaxSends: int32(maxSends), MinGapSeconds: gap.Seconds(),
	})
	if err != nil {
		return uuid.Nil, "", notFound(err)
	}
	return r.IdentityID, r.Email, nil
}

func (s IdentityStore) GetPendingLogin(ctx context.Context, tokenHash []byte, gap time.Duration) (identity.PendingInfo, int, int, error) {
	r, err := s.q.GetPendingLogin(ctx, GetPendingLoginParams{TokenHash: tokenHash, MinGapSeconds: gap.Seconds()})
	if err != nil {
		return identity.PendingInfo{}, 0, 0, notFound(err)
	}
	return identity.PendingInfo{Email: r.Email, CodeExpires: r.CodeExpiresAt.Time, ResendAt: r.ResendAt.Time}, int(r.Sends), int(r.Attempts), nil
}

func (s IdentityStore) EmailCodeOff(ctx context.Context, identityID uuid.UUID) (bool, error) {
	off, err := s.q.GetEmailCodeOff(ctx, identityID)
	return off, notFound(err)
}

func (s IdentityStore) SetEmailCodeOff(ctx context.Context, identityID uuid.UUID, off bool) error {
	return s.q.SetEmailCodeOff(ctx, SetEmailCodeOffParams{ID: identityID, EmailCodeOff: off})
}
