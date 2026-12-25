// Package webhooks holds the alert webhook rules (ADR-0026): event types,
// endpoint secrets, the signature header and the egress guard. customer-api
// and the worker share it; persistence and authorization live elsewhere.
package webhooks

import (
	"errors"
	"slices"
)

// Event types an endpoint can subscribe to. Migration 00021 maps audit
// actions to the deployment and guardrail types; the worker emits quota ones.
const (
	DeploymentApproved  = "deployment.approved"
	DeploymentPublished = "deployment.published"
	DeploymentPaused    = "deployment.paused"
	DeploymentResumed   = "deployment.resumed"
	DeploymentWithdrawn = "deployment.withdrawn"
	DeploymentHeld      = "deployment.held"
	DeploymentReleased  = "deployment.released"
	GuardrailPaused     = "guardrail.paused"
	QuotaThreshold      = "quota.threshold"
	// Test is sent only by "send test event"; nobody subscribes to it.
	Test = "webhook.test"
)

// Types lists the subscribable event types in display order.
var Types = []string{DeploymentApproved, DeploymentPublished, DeploymentPaused, DeploymentResumed, DeploymentWithdrawn,
	DeploymentHeld, DeploymentReleased, GuardrailPaused, QuotaThreshold}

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
