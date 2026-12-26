package authstore

// Hand-written, not generated: adapts the sqlc queries to identity.Store.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// IdentityStore is the customer identity.Store over schema `auth`.
type IdentityStore struct{ q *Queries }

var _ identity.Store = IdentityStore{}

// NewIdentityStore wraps db, which must connect as the role granted schema `auth`.
func NewIdentityStore(db DBTX) IdentityStore { return IdentityStore{q: New(db)} }

func (s IdentityStore) DeleteExpiredLoginFlows(ctx context.Context) error {
	return s.q.DeleteExpiredLoginFlows(ctx)
}

func (s IdentityStore) InsertLoginFlow(ctx context.Context, f identity.LoginFlow, ttl time.Duration) error {
	return s.q.InsertLoginFlow(ctx, InsertLoginFlowParams{
		StateHash: f.StateHash, CodeVerifier: f.CodeVerifier, Nonce: f.Nonce, ReturnTo: f.ReturnTo, StepUp: f.StepUp, TtlSeconds: ttl.Seconds(),
	})
}

func (s IdentityStore) TakeLoginFlow(ctx context.Context, stateHash []byte) (identity.LoginFlow, error) {
	row, err := s.q.TakeLoginFlow(ctx, stateHash)
	if err != nil {
		return identity.LoginFlow{}, notFound(err)
	}
	return identity.LoginFlow{StateHash: stateHash, CodeVerifier: row.CodeVerifier, Nonce: row.Nonce, ReturnTo: row.ReturnTo, StepUp: row.StepUp}, nil
}

func (s IdentityStore) UpsertIdentity(ctx context.Context, c identity.Claims) (uuid.UUID, error) {
	return s.q.UpsertIdentity(ctx, UpsertIdentityParams{Issuer: c.Issuer, Subject: c.Subject, Email: c.Email, DisplayName: c.Name, TwoFactor: c.TwoFactor, Username: c.Username})
}

func (s IdentityStore) InsertSession(ctx context.Context, identityID uuid.UUID, tokenHash []byte, authTime time.Time, idle, absolute time.Duration) error {
	return s.q.InsertSession(ctx, InsertSessionParams{
		IdentityID: identityID, TokenHash: tokenHash, AuthTime: pgtype.Timestamptz{Time: authTime, Valid: !authTime.IsZero()},
		IdleSeconds: idle.Seconds(), AbsoluteSeconds: absolute.Seconds(),
	})
}

func (s IdentityStore) ActiveSession(ctx context.Context, tokenHash []byte) (identity.ActiveSession, error) {
	row, err := s.q.GetActiveSession(ctx, tokenHash)
	if err != nil {
		return identity.ActiveSession{}, notFound(err)
	}
	return identity.ActiveSession{
		ID:         row.ID,
		Identity:   identity.Identity{ID: row.IdentityID, Email: row.Email, DisplayName: row.DisplayName, AuthTime: row.AuthTime.Time, TwoFactor: row.TwoFactor, Username: row.Username, EmailCodeOff: row.EmailCodeOff},
		NeedsTouch: row.NeedsTouch,
	}, nil
}

func (s IdentityStore) TouchSession(ctx context.Context, id uuid.UUID, idle time.Duration) error {
	return s.q.TouchSession(ctx, TouchSessionParams{ID: id, IdleSeconds: idle.Seconds()})
}

func (s IdentityStore) RevokeIdentitySessions(ctx context.Context, identityID uuid.UUID) error {
	return s.q.RevokeIdentitySessions(ctx, identityID)
}

func (s IdentityStore) RevokeSubjectSessions(ctx context.Context, issuer, subject string) (uuid.UUID, error) {
	id, err := s.q.RevokeSubjectSessions(ctx, RevokeSubjectSessionsParams{Issuer: issuer, Subject: subject})
	if err != nil {
		return uuid.Nil, notFound(err)
	}
	return id, nil
}

func (s IdentityStore) RevokeSession(ctx context.Context, tokenHash []byte) error {
	return s.q.RevokeSession(ctx, tokenHash)
}

func (s IdentityStore) RecordEvent(ctx context.Context, identityID uuid.UUID, action, outcome, requestID string) error {
	return s.q.InsertEvent(ctx, InsertEventParams{
		IdentityID: uuid.NullUUID{UUID: identityID, Valid: identityID != uuid.Nil}, Action: action, Outcome: outcome, RequestID: requestID,
	})
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}
