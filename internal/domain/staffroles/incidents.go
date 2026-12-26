package staffroles

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

var (
	// holders place incident holds; only security releases them (ADR-0021).
	holders     = []Role{Security, Operations}
	releasers   = []Role{Security}
	holdReaders = []Role{Security, Operations, StaffAdmin}
)

// Hold is a staff incident hold on one deployment.
type Hold struct {
	ID, OrgID, DeploymentID uuid.UUID
	StaffName, Reason       string
	HeldAt                  time.Time
	ReleasedAt              time.Time // zero while open
	ReleaseNote             string
}

// HoldDeployment pauses an active deployment and keeps its organization from
// resuming it until security staff release the hold. Nothing is signed.
func (s *Service) HoldDeployment(ctx context.Context, actor, orgID, deploymentID uuid.UUID, reason string) (uuid.UUID, error) {
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 10 || n > 500 {
		return uuid.Nil, fmt.Errorf("%w: the reason must be 10 to 500 characters", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, holders, "incident.hold", deploymentID); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		name, err := q.SupportStaffName(ctx, actor)
		if err != nil {
			return fmt.Errorf("staff name: %w", err)
		}
		id, err = q.StaffHoldDeployment(ctx, staffstore.StaffHoldDeploymentParams{OrgID: orgID, DeploymentID: deploymentID, StaffID: actor,
			StaffName: truncateName(name), Reason: reason, RequestID: requestID(ctx)})
		if err != nil {
			return noData(err, "hold deployment")
		}
		return auditOn(ctx, q, actor, "incident.hold", "success", "deployment", deploymentID)
	})
	return id, err
}

// ReleaseHold closes an open hold with a note (security only). The deployment
// stays paused; its organization resumes it when ready.
func (s *Service) ReleaseHold(ctx context.Context, actor, holdID uuid.UUID, note string) error {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 1 || n > 500 {
		return fmt.Errorf("%w: the note must be 1 to 500 characters", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, releasers, "incident.release", holdID); err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		if _, err := q.StaffReleaseHold(ctx, staffstore.StaffReleaseHoldParams{HoldID: holdID, StaffID: actor, Note: note, RequestID: requestID(ctx)}); err != nil {
			return noData(err, "release hold")
		}
		return auditOn(ctx, q, actor, "incident.release", "success", "deployment_hold", holdID)
	})
}

// Holds lists one page of holds, open ones first, then newest first, and the
// token for the next page ("" at the end).
func (s *Service) Holds(ctx context.Context, actor uuid.UUID, p paging.Request) ([]Hold, string, error) {
	params, err := holdCursor(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, holdReaders, "incident.list", uuid.Nil); err != nil {
		return nil, "", err
	}
	params.Search, params.MaxRows = search, limit+1
	rows, err := staffstore.New(s.pool).StaffListHolds(ctx, params)
	if err != nil {
		return nil, "", fmt.Errorf("list holds: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(r staffstore.StaffListHoldsRow) string {
		return paging.TextToken(strconv.FormatBool(!r.ReleasedAt.Valid)+" "+r.HeldAt.Time.UTC().Format(time.RFC3339Nano), r.ID)
	})
	out := make([]Hold, 0, len(rows))
	for _, r := range rows {
		out = append(out, Hold{ID: r.ID, OrgID: r.OrgID, DeploymentID: r.DeploymentID, StaffName: r.StaffName, Reason: r.Reason,
			HeldAt: r.HeldAt.Time, ReleasedAt: r.ReleasedAt.Time, ReleaseNote: r.ReleaseNote.String})
	}
	return out, next, nil
}

// holdCursor reads a holds page token, "<open> <held at>" and the hold's ID,
// into the query's cursor arguments.
func holdCursor(token string) (staffstore.StaffListHoldsParams, error) {
	key, id, ok, err := paging.ParseTextToken(token)
	if !ok || err != nil {
		return staffstore.StaffListHoldsParams{}, err
	}
	open, at, _ := strings.Cut(key, " ")
	o, err1 := strconv.ParseBool(open)
	t, err2 := time.Parse(time.RFC3339Nano, at)
	if err1 != nil || err2 != nil {
		return staffstore.StaffListHoldsParams{}, paging.ErrInvalid
	}
	return staffstore.StaffListHoldsParams{BeforeOpen: pgtype.Bool{Bool: o, Valid: true}, BeforeTime: pgtype.Timestamptz{Time: t, Valid: true},
		BeforeID: uuid.NullUUID{UUID: id, Valid: true}}, nil
}

// noData maps the functions' no_data_found (no such active deployment or open hold) to ErrNotFound.
func noData(err error, what string) error {
	if pe := new(pgconn.PgError); errors.As(err, &pe) && pe.Code == "P0002" {
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", what, err)
}
