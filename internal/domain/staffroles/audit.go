package staffroles

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// auditReaders may read the staff audit log.
var auditReaders = []Role{StaffAdmin, Security}

// AuditEvent is one staff action.
type AuditEvent struct {
	ID                         uuid.UUID
	OccurredAt                 time.Time
	ActorName, Action, Outcome string
	TargetType, RequestID      string
	TargetID                   uuid.UUID
}

// Audit returns one page (1 to 500, default 50) of staff audit events, newest
// first, and the token for the next page ("" at the end).
func (s *Service) Audit(ctx context.Context, actor uuid.UUID, p paging.Request) ([]AuditEvent, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 500, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, auditReaders, "audit.read", uuid.Nil); err != nil {
		return nil, "", err
	}
	rows, err := staffstore.New(s.pool).StaffListAudit(ctx, staffstore.StaffListAuditParams{BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
	if err != nil {
		return nil, "", fmt.Errorf("staff audit: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(r staffstore.StaffListAuditRow) string { return paging.TimeToken(r.OccurredAt.Time, r.ID) })
	out := make([]AuditEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEvent{ID: r.ID, OccurredAt: r.OccurredAt.Time, ActorName: r.ActorName, Action: r.Action, Outcome: r.Outcome,
			TargetType: r.TargetType.String, TargetID: r.TargetID.UUID, RequestID: r.RequestID})
	}
	return out, next, nil
}
