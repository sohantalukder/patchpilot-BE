package worker

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
)

// alertEvent is the union of the event data shapes migrations 00021, 00026
// and 00033, quotaAlerts and monitor firings write.
type alertEvent struct {
	App struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"app"`
	Deployment struct {
		ID             string `json:"id"`
		Platform       string `json:"platform"`
		Channel        string `json:"channel"`
		MaxBasisPoints int    `json:"maxBasisPoints"`
	} `json:"deployment"`
	Update *struct {
		Number int `json:"number"`
	} `json:"update"`
	Revision *struct {
		Number int `json:"number"`
		Schema struct {
			Name  string `json:"name"`
			Major int    `json:"major"`
		} `json:"schema"`
	} `json:"revision"`
	StoreRelease struct {
		Platform        string  `json:"platform"`
		Version         string  `json:"version"`
		Build           string  `json:"build"`
		Track           string  `json:"track"`
		Status          string  `json:"status"`
		RolloutFraction float64 `json:"rolloutFraction"`
	} `json:"storeRelease"`
	Issue struct {
		Number   int    `json:"number"`
		Type     string `json:"type"`
		Platform string `json:"platform"`
	} `json:"issue"`
	Monitor struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"monitor"`
	Level  string       `json:"level"`
	Reason string       `json:"reason"`
	Metric *metricEvent `json:"metric"`
	Paused []struct {
		Channel string `json:"channel"`
		Update  int    `json:"update"`
	} `json:"paused"`
	Actor   string `json:"actor"`
	Month   string `json:"month"`
	Percent int    `json:"percent"`
	Used    int64  `json:"used"`
	Limit   int64  `json:"limit"`
	Plan    string `json:"plan"`
}

// deploymentText is each deployment event's heading and what it means.
var deploymentText = map[string][2]string{
	webhooks.DeploymentApprovalRequested: {"Approval needed", "This deployment waits for an approver before it can roll out."},
	webhooks.DeploymentApproved:          {"Deployment approved", "This deployment was approved and can roll out."},
	webhooks.DeploymentPublished:         {"Deployment rolling out", "This deployment is rolling out to devices."},
	webhooks.DeploymentPaused:            {"Deployment paused", "No new devices get this update until someone resumes it."},
	webhooks.DeploymentResumed:           {"Deployment resumed", "This deployment is rolling out again."},
	webhooks.DeploymentWithdrawn:         {"Deployment withdrawn", "Devices that have this update go back to the previous one."},
	webhooks.DeploymentHeld:              {"Deployment held by PatchPilot", "PatchPilot support stopped this deployment. Open a support ticket to find out why."},
	webhooks.DeploymentReleased:          {"Hold released", "PatchPilot support released its hold on this deployment."},
	webhooks.GuardrailPaused:             {"Guardrail paused a deployment", "Too many devices rolled back this update, so its guardrail paused it."},
}

// storeText is each store event's heading.
var storeText = map[string]string{
	webhooks.StoreUploaded: "Store build uploaded", webhooks.StorePromoted: "Store release promoted",
	webhooks.StoreRolloutChanged: "Store rollout changed", webhooks.StoreHalted: "Store rollout halted",
	webhooks.StoreCompleted: "Store rollout complete", webhooks.StoreSubmitted: "Submitted for store review",
}

var platformNames = map[string]string{"ios": "iOS", "android": "Android"}

// alertFor turns one event into an email with links into the console.
func alertFor(consoleURL string, orgID uuid.UUID, org, typ string, data []byte) (notify.Alert, error) {
	var ev alertEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		return notify.Alert{}, fmt.Errorf("event data: %w", err)
	}
	base := strings.TrimRight(consoleURL, "/") + "/orgs/" + orgID.String()
	a := notify.Alert{Org: org, Manage: base + "/settings/notifications"}
	switch {
	case typ == webhooks.QuotaThreshold:
		a.Heading = fmt.Sprintf("%d%% of this month's activations used", ev.Percent)
		a.Summary = "Updates keep reaching devices. Look at your usage and plan before the month runs out."
		a.Details = [][2]string{{"Used", fmt.Sprintf("%s of %s", thousands(ev.Used), thousands(ev.Limit))}, {"Plan", ev.Plan}, {"Month", ev.Month}}
		a.Link, a.LinkLabel = base+"/settings/billing", "View usage"
	case typ == webhooks.IssueCreated:
		i := ev.Issue
		a.Heading = "New issue in " + ev.App.Name
		a.Summary = "A new kind of error reached your users. The console shows its stack, the steps before it and the devices."
		a.Details = [][2]string{{"App", ev.App.Name}, {"Issue", fmt.Sprintf("#%d", i.Number)}, {"Error type", i.Type}, {"Platform", platform(i.Platform)}}
		a.Link, a.LinkLabel = fmt.Sprintf("%s/apps/%s/stability/issues/%d", base, url.PathEscape(ev.App.ID), i.Number), "View issue"
		a.Subject = fmt.Sprintf("New issue #%d in %s: %s", i.Number, ev.App.Name, i.Type)
	case typ == webhooks.MonitorFired:
		monitorAlert(&a, base, ev)
	case strings.HasPrefix(typ, "store."):
		r := ev.StoreRelease
		a.Heading = storeText[typ]
		a.Summary = fmt.Sprintf("%s %s on %s is now %s.", ev.App.Name, r.Version, storeName(r.Platform), strings.ReplaceAll(r.Status, "_", " "))
		a.Details = [][2]string{{"App", ev.App.Name}, {"Version", r.Version + " (" + r.Build + ")"}, {"Track", r.Track}}
		if r.RolloutFraction > 0 && r.RolloutFraction < 1 {
			a.Details = append(a.Details, [2]string{"Rollout", fmt.Sprintf("%g%%", r.RolloutFraction*100)})
		}
		a.Link, a.LinkLabel = base+"/apps/"+url.PathEscape(ev.App.ID)+"/store", "View store releases"
	default:
		t, ok := deploymentText[typ]
		if !ok {
			return notify.Alert{}, fmt.Errorf("no email for event type %s", typ)
		}
		d := ev.Deployment
		what := "data"
		if ev.Update != nil {
			what = fmt.Sprintf("Update #%d", ev.Update.Number)
		} else if ev.Revision != nil {
			what = fmt.Sprintf("%s v%d, revision %d", ev.Revision.Schema.Name, ev.Revision.Schema.Major, ev.Revision.Number)
		}
		a.Heading, a.Summary = t[0], t[1]
		a.Details = [][2]string{{"App", ev.App.Name}, {"What", what}, {"Channel", d.Channel}, {"Platform", platform(d.Platform)},
			{"Rollout", fmt.Sprintf("up to %g%% of devices", float64(d.MaxBasisPoints)/100)}}
		a.Link, a.LinkLabel = base+"/apps/"+url.PathEscape(ev.App.ID)+"/deployments/"+url.PathEscape(d.ID), "View deployment"
		a.Subject = fmt.Sprintf("%s: %s, %s on %s", t[0], ev.App.Name, what, d.Channel)
	}
	if a.Subject == "" {
		a.Subject = a.Heading
		if ev.App.Name != "" {
			a.Subject += ": " + ev.App.Name
		}
	}
	a.Subject = "[" + org + "] " + a.Subject
	return a, nil
}

func platform(p string) string {
	if n, ok := platformNames[p]; ok {
		return n
	}
	return p
}

func storeName(p string) string {
	if p == "android" {
		return "Google Play"
	}
	return "the App Store"
}

// thousands writes n with comma separators: 12,345.
func thousands(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// issueReasons is each issue trigger's heading.
var issueReasons = map[string]string{
	"new": "New issue", "regressed": "Issue regressed", "escalating": "Issue escalating",
	"frequency": "Issue seen often", "users": "Issue reaching many installations",
}

// measureNames are the measures a number monitor reads, as people say them.
var measureNames = map[string]string{
	"count": "Count", "installations": "Installations", "crash_free": "Crash-free rate",
	"avg": "Average duration", "p50": "p50 duration", "p95": "p95 duration", "max": "Longest duration",
}

// monitorAlert fills a monitor firing's email (ADR-0048).
func monitorAlert(a *notify.Alert, base string, ev alertEvent) {
	app := base + "/apps/" + url.PathEscape(ev.App.ID) + "/stability"
	a.Link, a.LinkLabel = app+"/monitors/"+url.PathEscape(ev.Monitor.ID), "View monitor"
	if ev.Monitor.Kind == "issue" {
		i := ev.Issue
		a.Heading = issueReasons[ev.Reason] + " in " + ev.App.Name
		a.Summary = fmt.Sprintf("Your monitor %q fired for issue #%d.", ev.Monitor.Name, i.Number)
		a.Details = [][2]string{{"Monitor", ev.Monitor.Name}, {"Issue", fmt.Sprintf("#%d", i.Number)}, {"Error type", i.Type}, {"Platform", platform(i.Platform)}}
		a.Link, a.LinkLabel = fmt.Sprintf("%s/issues/%d", app, i.Number), "View issue"
		a.Subject = fmt.Sprintf("%s #%d in %s: %s", issueReasons[ev.Reason], i.Number, ev.App.Name, i.Type)
		return
	}
	m := ev.Metric
	if m == nil {
		m = &metricEvent{}
	}
	level := map[string]string{"critical": "Critical", "warning": "Warning", "resolved": "Resolved"}[ev.Level]
	a.Heading = level + ": " + ev.Monitor.Name
	a.Subject = a.Heading + " in " + ev.App.Name
	value := measureValue(m.Measure, m.Value)
	a.Summary = fmt.Sprintf("%s of %s was %s over the last %s.", measureNames[m.Measure], m.Dataset, value, minutes(m.WindowMinutes))
	side := "below"
	if m.Above {
		side = "above"
	}
	a.Details = [][2]string{{"App", ev.App.Name}, {"Value", value}, {"Critical", side + " " + measureValue(m.Measure, m.Critical)}}
	if m.Warning != nil {
		a.Details = append(a.Details, [2]string{"Warning", side + " " + measureValue(m.Measure, *m.Warning)})
	}
	if m.Query != "" {
		a.Details = append(a.Details, [2]string{"Filter", m.Query})
	}
	for _, p := range ev.Paused {
		what := "a data deployment"
		if p.Update > 0 {
			what = fmt.Sprintf("Update #%d", p.Update)
		}
		a.Details = append(a.Details, [2]string{"Paused", what + " on " + p.Channel})
	}
}

// measureValue writes a measure's value with its unit.
func measureValue(measure string, v float64) string {
	switch measure {
	case "crash_free":
		return fmt.Sprintf("%.2f%%", v)
	case "avg", "p50", "p95", "max":
		if v >= 1000 {
			return fmt.Sprintf("%.2f s", v/1000)
		}
		return fmt.Sprintf("%.0f ms", v)
	}
	return thousands(int64(v))
}

// minutes writes a window: 15 minutes, 1 hour, 6 hours.
func minutes(n int) string {
	switch {
	case n%60 != 0:
		return fmt.Sprintf("%d minutes", n)
	case n == 60:
		return "hour"
	}
	return fmt.Sprintf("%d hours", n/60)
}
