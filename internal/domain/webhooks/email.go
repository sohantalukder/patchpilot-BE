package webhooks

import (
	"slices"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
)

// EmailTypes are the event types a member may have emailed (ADR-0026
// amendment): every type except store syncs, which come every half hour.
var EmailTypes = slices.DeleteFunc(slices.Clone(Types), func(t string) bool { return t == StoreSynced })

// ReadPermission is what a member's role needs to receive an event of type t
// by email: usage needs billing, store changes need the store, issues need
// monitoring, the rest apps.
func ReadPermission(t string) authz.Permission {
	switch {
	case t == QuotaThreshold:
		return authz.BillingRead
	case strings.HasPrefix(t, "store."):
		return authz.StoreRead
	case strings.HasPrefix(t, "issue."), strings.HasPrefix(t, "monitor."):
		return authz.MonitoringRead
	default:
		return authz.AppsRead
	}
}
