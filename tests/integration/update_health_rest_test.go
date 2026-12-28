//go:build integration

package integration

import (
	"testing"
	"time"
)

// TestUpdateHealthAndProblemsOverREST covers ADR-0034's REST reads: an
// apps:read token sees an update's funnel and problem installations, a token
// without apps:read gets 403, and another organization's token gets 404.
func TestUpdateHealthAndProblemsOverREST(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, stranger := newCustomer(t, "owner"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Health over REST").GetId()
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	ago := func(d time.Duration) time.Time { return time.Now().UTC().Add(-d) }
	recorded(t, dl, eventBatch(s, "install-rest-a", ev("update_downloaded", s.update, ago(3*time.Hour), ""),
		ev("update_started", s.update, ago(2*time.Hour), ""), ev("update_rolled_back", s.update, ago(time.Hour), "unhealthy")), 3)
	recorded(t, dl, eventBatch(s, "install-rest-b", ev("update_download_failed", s.update, ago(time.Hour), "network")), 1)
	rollup(t)

	reader := mintToken(t, srv, owner, org, "apps:read")
	base := "/v1/apps/" + s.app + "/updates/" + s.update

	code, health := rest(t, srv, "GET", base+"/health", reader, nil)
	if code != 200 || health["minSample"] != float64(500) || health["retainedDays"] == nil {
		t.Fatalf("health = %d %v", code, health)
	}
	sum := map[string]float64{}
	for _, p := range health["points"].([]any) {
		for k, v := range p.(map[string]any) {
			if n, ok := v.(float64); ok {
				sum[k] += n
			}
		}
	}
	if sum["downloaded"] != 1 || sum["started"] != 1 || sum["rolledBack"] != 1 || sum["downloadFailed"] != 1 {
		t.Fatalf("funnel = %v", sum)
	}

	code, problems := rest(t, srv, "GET", base+"/problems", reader, nil)
	if code != 200 || len(problems["devices"].([]any)) != 2 || problems["windowDays"] == nil {
		t.Fatalf("problems = %d %v", code, problems)
	}
	counts := map[string]float64{}
	for _, c := range problems["counts"].([]any) {
		m := c.(map[string]any)
		counts[m["problem"].(string)] = m["installations"].(float64)
	}
	if len(counts) != 2 || counts["rollback.unhealthy"] != 1 || counts["download.network"] != 1 {
		t.Fatalf("counts = %v", counts)
	}
	code, filtered := rest(t, srv, "GET", base+"/problems?problem=download", reader, nil)
	if d := filtered["devices"].([]any); code != 200 || len(d) != 1 || d[0].(map[string]any)["installationId"] != "install-rest-b" {
		t.Fatalf("problem=download = %d %v", code, filtered)
	}
	if code, body := rest(t, srv, "GET", base+"/problems?problem=download'--", reader, nil); code != 400 {
		t.Fatalf("unknown problem filter = %d %v, want 400", code, body)
	}

	writer := mintToken(t, srv, owner, org, "deployments:write")
	strangerToken := mintToken(t, srv, stranger, strangerOrg, "apps:read")
	for _, path := range []string{base + "/health", base + "/problems"} {
		if code, body := rest(t, srv, "GET", path, writer, nil); code != 403 {
			t.Errorf("%s without apps:read = %d %v, want 403", path, code, body)
		}
		if code, body := rest(t, srv, "GET", path, strangerToken, nil); code != 404 {
			t.Errorf("%s from another organization = %d %v, want 404", path, code, body)
		}
	}
}
