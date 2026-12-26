//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// The activity log pages newest first without gaps or repeats, and searches
// by who acted or what happened in words, with LIKE wildcards
// taken literally.
func TestActivityLogPagesAndSearches(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner := newCustomer(t, "Ola Owner")
	org := newOrgFor(t, orgClient(srv, owner), "Paged").GetId()
	tx, err := pool(t, ownerURL).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", org); err != nil {
		t.Fatal(err)
	}
	// 25 system events at the same instant, so paging must break ties on ID.
	if _, err := tx.Exec(ctx, `INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, occurred_at)
		SELECT $1, 'deployment.hold', 'success', 'r-' || g, 'system', now() - interval '1 hour' FROM generate_series(1, 25) g`, org); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	c := orgClient(srv, owner)
	list := func(m *customerv1.ListAuditEventsRequest) *customerv1.ListAuditEventsData {
		t.Helper()
		m.OrganizationId = org
		res, err := c.ListAuditEvents(ctx, req(m))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData()
	}

	seen, pages, token := map[string]bool{}, 0, ""
	var total int
	for {
		d := list(&customerv1.ListAuditEventsRequest{PageSize: 10, PageToken: token})
		pages++
		for _, e := range d.GetEvents() {
			if seen[e.GetId()] {
				t.Fatalf("event %s on two pages", e.GetId())
			}
			seen[e.GetId()] = true
		}
		total += len(d.GetEvents())
		if token = d.GetNextPageToken(); token == "" {
			break
		}
	}
	all := len(list(&customerv1.ListAuditEventsRequest{PageSize: 200}).GetEvents())
	if total != all || all < 26 || pages != (all+9)/10 {
		t.Fatalf("paged %d events in %d pages, one page holds %d", total, pages, all)
	}

	for search, want := range map[string]int{"ola": all - 25, "OWNER": all - 25, "PatchPilot": 25, "%": 0, "_": 0, "nobody": 0} {
		if got := len(list(&customerv1.ListAuditEventsRequest{PageSize: 200, Search: search}).GetEvents()); got != want {
			t.Errorf("search %q: %d events, want %d", search, got, want)
		}
	}
	if got := len(list(&customerv1.ListAuditEventsRequest{PageSize: 200, Search: "deployment HOLD"}).GetEvents()); got != 25 {
		t.Errorf("search by what happened: %d events, want 25", got)
	}
	_, err = c.ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org, PageToken: "not-a-token"}))
	wantCode(t, "bad page token", err, connect.CodeInvalidArgument)
	_, err = c.ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org, Search: fmt.Sprintf("%0101d", 0)}))
	wantCode(t, "search too long", err, connect.CodeInvalidArgument)
}
