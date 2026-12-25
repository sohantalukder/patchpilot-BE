package staffroles

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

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

// Audit returns the latest limit (1 to 500) staff audit events, newest first.
func (s *Service) Audit(ctx context.Context, actor uuid.UUID, limit int) ([]AuditEvent, error) {
	if limit < 1 || limit > 500 {
		return nil, fmt.Errorf("%w: limit must be 1 to 500", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, auditReaders, "audit.read", uuid.Nil); err != nil {
		return nil, err
	}
	rows, err := staffstore.New(s.pool).StaffListAudit(ctx, int32(limit))
	if err != nil {
		return nil, fmt.Errorf("staff audit: %w", err)
	}
	out := make([]AuditEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEvent{ID: r.ID, OccurredAt: r.OccurredAt.Time, ActorName: r.ActorName, Action: r.Action, Outcome: r.Outcome,
			TargetType: r.TargetType.String, TargetID: r.TargetID.UUID, RequestID: r.RequestID})
	}
	return out, nil
}
