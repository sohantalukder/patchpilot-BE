package billing

import (
	"testing"
	"time"
)

func TestEffectivePlan(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	free, pro := Plan{Code: "free"}, Plan{Code: "pro"}
	sub := func(status string, pastDue time.Duration) *Subscription {
		s := &Subscription{Plan: pro, Status: status}
		if status == StatusPastDue {
			s.PastDueSince = now.Add(-pastDue)
		}
		return s
	}
	cases := []struct {
		name string
		sub  *Subscription
		want string
	}{
		{"no subscription", nil, "free"},
		{"active", sub(StatusActive, 0), "pro"},
		{"trialing", sub(StatusTrialing, 0), "pro"},
		{"past due inside grace", sub(StatusPastDue, PaymentGrace-time.Second), "pro"},
		{"past due at grace end", sub(StatusPastDue, PaymentGrace), "free"},
		{"paused", sub(StatusPaused, 0), "free"},
		{"canceled", sub(StatusCanceled, 0), "free"},
		{"unknown status", sub("weird", 0), "free"},
	}
	for _, c := range cases {
		if got := Effective(c.sub, free, now).Code; got != c.want {
			t.Errorf("%s: plan %q, want %q", c.name, got, c.want)
		}
	}
}

func TestQuotaRestriction(t *testing.T) {
	over := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	q := Quota{Used: 5001, Limit: 5000, OverSince: over}
	if q.Restricted(over.Add(QuotaGrace - time.Second)) {
		t.Error("restricted inside the grace")
	}
	if !q.Restricted(over.Add(QuotaGrace)) {
		t.Error("not restricted when the grace ends")
	}
	if (Quota{Used: 5000, Limit: 5000}).Restricted(over.AddDate(1, 0, 0)) {
		t.Error("restricted at exactly the limit")
	}
	if !(Quota{}).RestrictedAt().IsZero() {
		t.Error("restriction time set without going over")
	}
}

func TestMonthOf(t *testing.T) {
	east := time.FixedZone("UTC+6", 6*3600)
	got := MonthOf(time.Date(2027, 1, 1, 3, 0, 0, 0, east))
	if want := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("MonthOf = %v, want %v (UTC month)", got, want)
	}
}
