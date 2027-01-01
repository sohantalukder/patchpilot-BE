// Package webhooks holds the alert webhook rules (ADR-0026): event types,
// endpoint secrets, the signature header and the egress guard. customer-api
// and the worker share it; persistence and authorization live elsewhere.
package webhooks

import (
	"errors"
	"slices"
)

// Event types an endpoint can subscribe to. Migrations 00021, 00026 and 00033
// map audit actions to the deployment, guardrail and store types; the worker emits quota ones.
const (
	// DeploymentApprovalRequested: a deployment was created waiting for approval.
	DeploymentApprovalRequested = "deployment.approval_requested"
	DeploymentApproved          = "deployment.approved"
	DeploymentPublished         = "deployment.published"
	DeploymentPaused            = "deployment.paused"
	DeploymentResumed           = "deployment.resumed"
	DeploymentWithdrawn         = "deployment.withdrawn"
	DeploymentHeld              = "deployment.held"
	DeploymentReleased          = "deployment.released"
	GuardrailPaused             = "guardrail.paused"
	QuotaThreshold              = "quota.threshold"
	// Store release changes (ADR-0031), mapped from store_release.* audit
	// actions by migration 00026: the CLI's reports, the worker's actions and syncs.
	StoreUploaded       = "store.uploaded"
	StorePromoted       = "store.promoted"
	StoreRolloutChanged = "store.rollout_changed"
	StoreHalted         = "store.halted"
	StoreCompleted      = "store.completed"
	StoreSubmitted      = "store.submitted"
	StoreSynced         = "store.synced"
	// IssueCreated: a verified error opened a new monitoring issue (ADR-0036 §22).
	// Its data names the issue's number, error type and platform, never its message.
	IssueCreated = "issue.created"
	// MonitorFired: a monitor fired, warned or resolved (ADR-0048). It goes only to the
	// monitor's own targets, so it isn't in Types and nothing subscribes to it.
	MonitorFired = "monitor.fired"
	// Test is sent only by "send test event"; nobody subscribes to it.
	Test = "webhook.test"
)

// Types lists the subscribable event types in display order.
var Types = []string{DeploymentApprovalRequested, DeploymentApproved, DeploymentPublished, DeploymentPaused, DeploymentResumed, DeploymentWithdrawn,
	DeploymentHeld, DeploymentReleased, GuardrailPaused, QuotaThreshold,
	StoreUploaded, StorePromoted, StoreRolloutChanged, StoreHalted, StoreCompleted, StoreSubmitted, StoreSynced, IssueCreated}

// QuotaThresholds are the percentages of a month's activations that send quota.threshold once each.
var QuotaThresholds = []int{80, 100}

// ErrNoTypes means a subscription named no known event type.
var ErrNoTypes = errors.New("choose at least one event type")

// EventTypes returns in's known types once each, in Types order. Unknown types are an error.
func EventTypes(in []string) ([]string, error) {
	for _, t := range in {
		if !slices.Contains(Types, t) {
			return nil, errors.New("unknown event type " + t)
		}
	}
	var out []string
	for _, t := range Types {
		if slices.Contains(in, t) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, ErrNoTypes
	}
	return out, nil
}
