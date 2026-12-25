package tenancy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// RootInfo is a stored trust root (ADR-0014).
type RootInfo struct {
	Version   int64
	Envelope  []byte
	ExpiresAt time.Time
	CreatedAt time.Time
}

// ErrNoRoot means the app has no trust root yet.
var ErrNoRoot = errors.New("this app has no trust root yet; upload one with `patchpilot root push`")

var needRootsWrite = need{scope: ScopeRootsWrite}

// PushRoot verifies envelope as the app's next root (or its first, version 1)
// and stores it. Refused roots are audited.
func (s *Service) PushRoot(ctx context.Context, a Actor, orgID, appID uuid.UUID, envelope []byte) (RootInfo, error) {
	if err := refusePrivateKeys(envelope); err != nil {
		return RootInfo{}, err
	}
	env, err := signing.ParseEnvelope(envelope, signing.MaxRootEnvelope)
	if err != nil {
		return RootInfo{}, invalidSignature(err)
	}
	var out RootInfo
	err = s.as(ctx, a, orgID, needRootsWrite, "root.upload", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		trusted, _, err := latestRoot(ctx, q, orgID, appID)
		if err != nil && !errors.Is(err, ErrNoRoot) {
			return err
		}
		next, err := signing.VerifyRoot(trusted, env, time.Now())
		if err != nil {
			return invalidSignature(err)
		}
		if next.AppID != appID.String() {
			return invalidSignature(fmt.Errorf("%w: the root names app %s", signing.ErrApp, next.AppID))
		}
		payload, _ := env.PayloadBytes()
		sum := sha256.Sum256(payload)
		err = q.InsertRoot(ctx, tenantstore.InsertRootParams{
			OrgID: orgID, AppID: appID, Version: next.Version, Envelope: envelope, PayloadSha256: hex.EncodeToString(sum[:]),
			ExpiresAt: timestamptz(next.Expires()), CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: root version %d was uploaded at the same time; pull the latest root and try again", ErrConflict, next.Version)
		}
		if err != nil {
			return fmt.Errorf("insert root: %w", err)
		}
		out = RootInfo{Version: next.Version, Envelope: envelope, ExpiresAt: next.Expires(), CreatedAt: time.Now()}
		return audit(ctx, q, m, "root.upload", "success", "app", appID)
	})
	if errors.Is(err, ErrInvalidArgument) {
		return out, errors.Join(err, s.auditFailure(ctx, a, orgID, "root.upload", "app", appID))
	}
	return out, err
}

// LatestRoot returns the app's newest trust root.
func (s *Service) LatestRoot(ctx context.Context, a Actor, orgID, appID uuid.UUID) (RootInfo, error) {
	var out RootInfo
	err := s.as(ctx, a, orgID, needAppsRead, "root.get", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		_, row, err := latestRoot(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		out = RootInfo{Version: row.Version, Envelope: row.Envelope, ExpiresAt: row.ExpiresAt.Time, CreatedAt: row.CreatedAt.Time}
		return nil
	})
	return out, err
}

// latestRoot loads and re-parses the newest stored root.
func latestRoot(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID) (*signing.Root, tenantstore.GetLatestRootRow, error) {
	row, err := q.GetLatestRoot(ctx, tenantstore.GetLatestRootParams{OrgID: orgID, AppID: appID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, row, ErrNoRoot
	}
	if err != nil {
		return nil, row, fmt.Errorf("get latest root: %w", err)
	}
	r, err := parseStoredRoot(row.Version, row.Envelope)
	return r, row, err
}

// parseStoredRoot re-parses a root envelope that was verified when stored.
func parseStoredRoot(version int64, envelope []byte) (*signing.Root, error) {
	env, err := signing.ParseEnvelope(envelope, signing.MaxRootEnvelope)
	if err != nil {
		return nil, fmt.Errorf("stored root %d: %w", version, err)
	}
	payload, _ := env.PayloadBytes()
	r, err := signing.ParseRoot(payload)
	if err != nil {
		return nil, fmt.Errorf("stored root %d: %w", version, err)
	}
	return r, nil
}

// invalidSignature turns a verification failure into an argument error the
// transport shows, keeping the protocol's failure class in the message.
func invalidSignature(err error) error {
	return fmt.Errorf("%w: %s (%v)", ErrInvalidArgument, signing.Code(err), err)
}

// refusePrivateKeys rejects bodies carrying a PEM private key. No endpoint
// takes one; this catches a wrong file before anything else reads it.
func refusePrivateKeys(body []byte) error {
	if bytes.Contains(body, []byte("PRIVATE KEY")) {
		return fmt.Errorf("%w: this looks like a private key; never send private keys, send the signed envelope", ErrInvalidArgument)
	}
	return nil
}

// auditFailure records a refused high-risk request in its own transaction,
// because the refused one was rolled back.
func (s *Service) auditFailure(ctx context.Context, a Actor, orgID uuid.UUID, action, targetType string, targetID uuid.UUID) error {
	if a.token == nil || a.token.OrgID != orgID {
		return nil
	}
	m := member{identityID: a.token.TokenID, orgID: orgID, actorType: "api_token"}
	return inPool(ctx, s.pool, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
			return err
		}
		return audit(ctx, q, m, action, "failure", targetType, targetID)
	})
}
