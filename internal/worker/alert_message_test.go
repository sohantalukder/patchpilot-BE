package worker

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
)

func TestAlertEmailsDescribeEachKindOfEvent(t *testing.T) {
	org := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	base := "https://app.example.com/orgs/" + org.String()
	for _, c := range []struct {
		typ, data, subject, link string
		detail                   [2]string
	}{
		{webhooks.GuardrailPaused, `{"app":{"id":"a1","name":"Shop"},"deployment":{"id":"d1","platform":"ios","channel":"production","maxBasisPoints":2500},"update":{"number":7}}`,
			"[Acme] Guardrail paused a deployment: Shop, Update #7 on production", base + "/apps/a1/deployments/d1", [2]string{"Rollout", "up to 25% of devices"}},
		{webhooks.QuotaThreshold, `{"month":"2026-12","percent":80,"used":8000,"limit":10000,"plan":"Team"}`,
			"[Acme] 80% of this month's activations used", base + "/settings/billing", [2]string{"Used", "8,000 of 10,000"}},
		{webhooks.StoreHalted, `{"app":{"id":"a1","name":"Shop"},"storeRelease":{"platform":"android","version":"2.1.0","build":"210","track":"production","status":"halted","rolloutFraction":0.2}}`,
			"[Acme] Store rollout halted: Shop", base + "/apps/a1/store", [2]string{"Rollout", "20%"}},
		{webhooks.MonitorFired, `{"app":{"id":"a1","name":"Shop"},"monitor":{"id":"m1","name":"Regressions","kind":"issue"},"level":"fired","reason":"regressed","issue":{"number":12,"type":"StateError","platform":"ios"}}`,
			"[Acme] Issue regressed #12 in Shop: StateError", base + "/apps/a1/stability/issues/12", [2]string{"Monitor", "Regressions"}},
		{webhooks.MonitorFired, `{"app":{"id":"a1","name":"Shop"},"monitor":{"id":"m1","name":"Crash-free","kind":"metric"},"level":"critical","reason":"threshold","metric":{"dataset":"sessions","measure":"crash_free","windowMinutes":60,"value":97.1,"critical":98},"paused":[{"channel":"production","update":12}]}`,
			"[Acme] Critical: Crash-free in Shop", base + "/apps/a1/stability/monitors/m1", [2]string{"Paused", "Update #12 on production"}},
	} {
		a, err := alertFor("https://app.example.com/", org, "Acme", c.typ, []byte(c.data))
		if err != nil {
			t.Fatalf("%s: %v", c.typ, err)
		}
		if a.Subject != c.subject || a.Link != c.link || a.Manage != base+"/settings/notifications" {
			t.Errorf("%s: subject %q link %q manage %q", c.typ, a.Subject, a.Link, a.Manage)
		}
		found := false
		for _, d := range a.Details {
			found = found || d == c.detail
		}
		if !found {
			t.Errorf("%s: details %v lack %v", c.typ, a.Details, c.detail)
		}
	}
	if _, err := alertFor("https://app.example.com", org, "Acme", "webhook.test", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "no email") {
		t.Fatalf("unknown type: %v", err)
	}
}

func TestEveryEmailTypeHasText(t *testing.T) {
	for _, typ := range webhooks.EmailTypes {
		if _, err := alertFor("https://x", uuid.Nil, "o", typ, []byte(`{}`)); err != nil {
			t.Errorf("%s: %v", typ, err)
		}
	}
}

// A new-issue email names the issue's number, type and platform and links to
// it; the message is never in the event data, so even a hostile one can't reach the mail.
func TestNewIssueEmailCarriesNoMessage(t *testing.T) {
	org := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	data := `{"app":{"id":"a1","name":"Shop"},"issue":{"number":12,"type":"TypeError","platform":"android"},"message":"<a href=\"https://evil.example\">reset your password</a>"}`
	a, err := alertFor("https://app.example.com", org, "Acme", webhooks.IssueCreated, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if a.Subject != "[Acme] New issue #12 in Shop: TypeError" || a.Link != "https://app.example.com/orgs/"+org.String()+"/apps/a1/stability/issues/12" {
		t.Fatalf("alert = %+v", a)
	}
	all := a.Subject + a.Heading + a.Summary + a.Link
	for _, d := range a.Details {
		all += d[0] + d[1]
	}
	if strings.Contains(all, "evil") || strings.Contains(all, "password") || !strings.Contains(all, "Android") {
		t.Fatalf("alert text = %q", all)
	}
}

func TestSlackTextEscapesAndLinks(t *testing.T) {
	got := slackText("Critical: <b> & co", "Value fell.", [][2]string{{"Value", "97.10%"}}, "https://app.example.com/x", "View monitor")
	want := "*Critical: &lt;b&gt; &amp; co*\nValue fell.\nValue: 97.10%\n<https://app.example.com/x|View monitor>"
	if got != want {
		t.Errorf("slackText = %q, want %q", got, want)
	}
}
