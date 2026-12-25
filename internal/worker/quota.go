package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// quotaAlerts emits quota.threshold once per organization, month and
// threshold when this month's healthy activations reach 80% and 100% of the
// effective plan's limit (ADR-0026). It runs after a recompute, in its tenant context.
func quotaAlerts(ctx context.Context, q *workerstore.Queries, orgID uuid.UUID, now time.Time) error {
	month := billing.MonthOf(now)
	st, err := q.QuotaState(ctx, workerstore.QuotaStateParams{OrgID: orgID, Month: pgtype.Date{Time: month, Valid: true}})
	if err != nil {
		return fmt.Errorf("quota state: %w", err)
	}
	plan := billing.Plan{Name: st.FreeName, MonthlyActivations: int(st.FreeLimit)}
	if st.SubStatus.Valid {
		sub := billing.Subscription{Status: st.SubStatus.String, PastDueSince: st.SubPastDueSince.Time,
			Plan: billing.Plan{Name: st.SubPlanName.String, MonthlyActivations: int(st.SubLimit.Int32)}}
		plan = billing.Effective(&sub, plan, now)
	}
	for _, pct := range webhooks.QuotaThresholds {
		if plan.MonthlyActivations <= 0 || st.Used*100 < int64(pct)*int64(plan.MonthlyActivations) {
			continue
		}
		key := fmt.Sprintf("quota:%s:%d", month.Format("2006-01"), pct)
		data, err := json.Marshal(map[string]any{"month": month.Format("2006-01"), "percent": pct, "used": st.Used,
			"limit": plan.MonthlyActivations, "plan": plan.Name})
		if err != nil {
			return err
		}
		if err := q.EmitWebhookEvent(ctx, workerstore.EmitWebhookEventParams{OrgID: orgID, Type: webhooks.QuotaThreshold, Data: data,
			DedupeKey: pgtype.Text{String: key, Valid: true}}); err != nil {
			return fmt.Errorf("emit quota event: %w", err)
		}
	}
	return nil
}
