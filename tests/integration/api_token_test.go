//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func tokenClient(srv *httptest.Server, p person) customerv1connect.ApiTokensClient {
	return customerv1connect.NewApiTokensClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

func getOrgWithToken(t *testing.T, srv *httptest.Server, orgID, authorization string) *http.Response {
	t.Helper()
	r, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/organizations/"+orgID, nil)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	res, err := srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestAPITokensAreScopedHashedExpiringAndRevocable(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, viewer, other := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "other")
	org := newOrgFor(t, orgClient(srv, owner), "Tokens").GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	otherOrg := newOrgFor(t, orgClient(srv, other), "Other").GetId()
	tc := tokenClient(srv, owner)

	create := func(days int32, scopes ...string) (*customerv1.CreateApiTokenResponse, error) {
		res, err := tc.CreateApiToken(ctx, req(&customerv1.CreateApiTokenRequest{OrganizationId: org, Name: "CI", Scopes: scopes, LifetimeDays: days}))
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}
	created, err := create(30, "org:read")
	if err != nil {
		t.Fatal(err)
	}
	secret := created.GetData().GetSecret()
	if !strings.HasPrefix(secret, "ppat_") || len(secret) != 48 || !strings.HasPrefix(secret, created.GetData().GetApiToken().GetPrefix()) {
		t.Fatalf("secret %q / prefix %q", secret, created.GetData().GetApiToken().GetPrefix())
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM api_tokens WHERE token_hash = $1 AND position($2 in prefix) = 0", tokenHash(secret), secret[13:]); n != 1 {
		t.Fatalf("token stored by hash only: %d rows", n)
	}

	res := getOrgWithToken(t, srv, org, "Bearer "+secret)
	var body struct {
		Data struct{ ID, Name string }
		Meta struct{ RequestID string }
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != 200 || body.Data.Name != "Tokens" || body.Meta.RequestID == "" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("GET own org = %d %+v, err %v", res.StatusCode, body, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM api_tokens WHERE last_used_at IS NOT NULL"); n != 1 {
		t.Fatal("last_used_at not recorded")
	}

	for name, tt := range map[string]struct {
		org, auth string
		want      int
	}{
		"other organization":   {otherOrg, "Bearer " + secret, 404},
		"random organization":  {uuid.NewString(), "Bearer " + secret, 404},
		"no token":             {org, "", 401},
		"wrong scheme":         {org, "Basic " + secret, 401},
		"made-up token":        {org, "Bearer ppat_" + strings.Repeat("A", 43), 401},
		"session cookie value": {org, "Bearer " + owner.Token, 401},
		"malformed org id":     {"not-a-uuid", "Bearer " + secret, 400},
	} {
		res := getOrgWithToken(t, srv, tt.org, tt.auth)
		if res.StatusCode != tt.want {
			t.Errorf("%s: status %d, want %d", name, res.StatusCode, tt.want)
		}
		if tt.want == 401 && res.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: missing WWW-Authenticate", name)
		}
	}

	// The token is not a dashboard session.
	_, err = orgClient(srv, person{Token: secret}).ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{}))
	wantCode(t, "token used as session", err, connect.CodeUnauthenticated)

	// Validation and permissions.
	for name, days := range map[string]int32{"zero days": 0, "366 days": 366, "overflowing days": 2147483647} {
		_, err := create(days, "org:read")
		wantCode(t, name, err, connect.CodeInvalidArgument)
	}
	_, err = create(30, "billing:write")
	wantCode(t, "unknown scope", err, connect.CodeInvalidArgument)
	_, err = create(30)
	wantCode(t, "no scope", err, connect.CodeInvalidArgument)
	_, err = tokenClient(srv, viewer).CreateApiToken(ctx, req(&customerv1.CreateApiTokenRequest{OrganizationId: org, Name: "x", Scopes: []string{"org:read"}, LifetimeDays: 1}))
	wantCode(t, "viewer creates token", err, connect.CodePermissionDenied)
	_, err = tokenClient(srv, other).ListApiTokens(ctx, req(&customerv1.ListApiTokensRequest{OrganizationId: org}))
	wantCode(t, "other tenant lists tokens", err, connect.CodeNotFound)
	_, err = tokenClient(srv, other).RevokeApiToken(ctx, req(&customerv1.RevokeApiTokenRequest{OrganizationId: otherOrg, ApiTokenId: created.GetData().GetApiToken().GetId()}))
	wantCode(t, "other tenant revokes via own org", err, connect.CodeNotFound)

	// Expiry and revocation take effect immediately.
	expiring, err := create(1, "org:read")
	if err != nil {
		t.Fatal(err)
	}
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), "UPDATE api_tokens SET expires_at = created_at + interval '1 millisecond' WHERE token_hash = $1", tokenHash(expiring.GetData().GetSecret())); err != nil {
		t.Fatal(err)
	}
	if res := getOrgWithToken(t, srv, org, "Bearer "+expiring.GetData().GetSecret()); res.StatusCode != 401 {
		t.Errorf("expired token: status %d, want 401", res.StatusCode)
	}
	if _, err := tc.RevokeApiToken(ctx, req(&customerv1.RevokeApiTokenRequest{OrganizationId: org, ApiTokenId: created.GetData().GetApiToken().GetId()})); err != nil {
		t.Fatal(err)
	}
	if res := getOrgWithToken(t, srv, org, "Bearer "+secret); res.StatusCode != 401 {
		t.Errorf("revoked token: status %d, want 401", res.StatusCode)
	}

	list := must(tc.ListApiTokens(ctx, req(&customerv1.ListApiTokensRequest{OrganizationId: org}))).Msg.GetData().GetApiTokens()
	revokedSeen := false
	for _, tok := range list {
		revokedSeen = revokedSeen || (tok.GetId() == created.GetData().GetApiToken().GetId() && tok.GetRevokeTime() != nil)
	}
	if len(list) != 2 || !revokedSeen {
		t.Fatalf("token list = %v", list)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('api_token.create', 'api_token.revoke') AND outcome = 'success'"); n != 3 {
		t.Fatalf("token audit events = %d, want 3 (two creates, one revoke)", n)
	}
}
