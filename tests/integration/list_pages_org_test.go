//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// The organization lists page without gaps or repeats and search what the
// console shows: organization names, members, invitations, tokens, support
// requests, tickets, webhook endpoints and deliveries.
func TestOrganizationListsPageAndSearch(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner := newCustomer(t, "Pia Pager")
	oc := orgClient(srv, owner)
	org := newOrgFor(t, oc, "Pages Alpha").GetId()
	newOrgFor(t, oc, "pages beta")
	newOrgFor(t, oc, "Gamma")
	orgID := uuid.MustParse(org)
	owners := pool(t, ownerURL)
	seed := func(sql string, args ...any) {
		t.Helper()
		if err := execInTenant(owners, orgID, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	checkPages(t, "organizations", func(size int32, token, search string) ([]string, string, error) {
		res, err := oc.ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetOrganizations(), (*customerv1.Organization).GetName), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"PAGES": 2, "gamma": 1, "%": 0})

	for _, name := range []string{"Mira Search", "mira other", "Zed"} {
		seed("INSERT INTO memberships (org_id, identity_id, role) VALUES ($1, $2, 'viewer')", orgID, newCustomer(t, name).ID)
	}
	checkPages(t, "members", func(size int32, token, search string) ([]string, string, error) {
		res, err := oc.ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetMembers(), (*customerv1.Member).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 4, map[string]int{"mira": 2, "example.test": 4, "%": 0})

	seed(`INSERT INTO invitations (org_id, email, role, token_hash, invited_by, expires_at, created_at)
		SELECT $1::uuid, 'invitee' || g || '@example.test', CASE WHEN g = 1 THEN 'qa' ELSE 'viewer' END, sha256(convert_to($1::uuid::text || g, 'UTF8')), $2,
		       now() + interval '7 days', now() - interval '1 hour'
		FROM generate_series(1, 3) g`, orgID, owner.ID)
	checkPages(t, "invitations", func(size int32, token, search string) ([]string, string, error) {
		res, err := oc.ListInvitations(ctx, req(&customerv1.ListInvitationsRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetInvitations(), (*customerv1.Invitation).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"INVITEE2": 1, "qa": 1})

	seed(`INSERT INTO api_tokens (org_id, name, prefix, token_hash, scopes, created_by, created_at, expires_at)
		SELECT $1::uuid, CASE WHEN g = 1 THEN 'Deploy bot' ELSE 'CI ' || g END, 'ppat_page000' || g, sha256(convert_to('tok' || $1::uuid::text || g, 'UTF8')),
		       ARRAY['org:read'], $2, now() - interval '1 hour', now() + interval '30 days'
		FROM generate_series(1, 3) g`, orgID, owner.ID)
	tc := tokenClient(srv, owner)
	checkPages(t, "api tokens", func(size int32, token, search string) ([]string, string, error) {
		res, err := tc.ListApiTokens(ctx, req(&customerv1.ListApiTokensRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetApiTokens(), (*customerv1.ApiToken).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"deploy": 1, "ppat_page": 3})

	staffSrv := staffServer(t, "mfa")
	for i, name := range []string{"Sam One", "Sam Two", "Ria"} {
		staff := newStaff(t, name)
		if _, err := owners.Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, 'support')", staff.ID); err != nil {
			t.Fatal(err)
		}
		requestAccess(t, staffSrv, staff, org, []string{"Look at the failing rollout", "Check billing setup", "Check the webhooks"}[i])
	}
	sc := supportClient(srv, owner)
	checkPages(t, "support grants", func(size int32, token, search string) ([]string, string, error) {
		res, err := sc.ListGrants(ctx, req(&customerv1.ListGrantsRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetGrants(), (*customerv1.SupportGrant).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"ROLLOUT": 1, "sam": 2, "requested": 3})

	seed(`INSERT INTO tickets (org_id, number, org_name, subject, created_by, created_by_name, updated_at)
		SELECT $1, 100 + g, 'Pages Alpha', CASE WHEN g = 1 THEN 'Crash after update' ELSE 'Question ' || g END, $2, 'Pia Pager', now() - g * interval '1 minute'
		FROM generate_series(1, 3) g`, orgID, owner.ID)
	kc := ticketsClient(srv, owner)
	checkPages(t, "tickets", func(size int32, token, search string) ([]string, string, error) {
		res, err := kc.ListTickets(ctx, req(&customerv1.ListTicketsRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetTickets(), func(s *customerv1.TicketSummary) string { return s.GetSubject() }), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"crash": 1, "102": 1, "pia": 3})

	hook := uuid.Must(uuid.NewV7())
	seed(`INSERT INTO webhook_endpoints (id, org_id, url, event_types, secret_sealed, secret_hint, created_by, created_at)
		SELECT CASE WHEN g = 1 THEN $3 ELSE gen_random_uuid() END, $1, 'https://hooks' || g || '.example.test/in', ARRAY['deployment.created'],
		       decode(repeat('ab', 32), 'hex'), 'ppwh_abcdef', $2, now() - interval '1 hour'
		FROM generate_series(1, 3) g`, orgID, owner.ID, hook)
	seed(`WITH ev AS (INSERT INTO webhook_events (org_id, type, data) SELECT $1, t, '{}' FROM unnest(ARRAY['deployment.created', 'deployment.created', 'webhook.test']) t RETURNING id, type)
		INSERT INTO webhook_deliveries (org_id, endpoint_id, event_id, state, status_code)
		SELECT $1, $2, id, 'failed', CASE WHEN type = 'webhook.test' THEN 503 ELSE 200 END FROM ev`, orgID, hook)
	wc := webhooksClient(srv, owner)
	checkPages(t, "webhooks", func(size int32, token, search string) ([]string, string, error) {
		res, err := wc.ListWebhooks(ctx, req(&customerv1.ListWebhooksRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetWebhooks(), (*customerv1.Webhook).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"HOOKS2": 1, "example.test": 3})
	checkPages(t, "webhook deliveries", func(size int32, token, search string) ([]string, string, error) {
		res, err := wc.ListWebhookDeliveries(ctx, req(&customerv1.ListWebhookDeliveriesRequest{OrganizationId: org, WebhookId: hook.String(), PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetDeliveries(), (*customerv1.WebhookDelivery).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"webhook.test": 1, "503": 1, "deployment": 2})
}
