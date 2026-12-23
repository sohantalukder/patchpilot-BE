//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/admin/v1"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
)

// A session from one surface never works on the other (ADR-0003), whether it
// is sent under its own cookie name or renamed to the other surface's.
func TestSessionsDoNotCrossSurfaces(t *testing.T) {
	ctx := context.Background()
	cust, staff := customerServer(t), staffServer(t, "mfa")
	customerToken := signIn(t, cust, "/").Token
	staffToken := signInAs(t, staff, "/", staffAccount).Token

	for name, cookie := range map[string]string{
		"customer cookie":                          customerAccount.cookie + "=" + customerToken,
		"customer token renamed":                   staffAccount.cookie + "=" + customerToken,
		"customer cookie beside a bogus staff one": customerAccount.cookie + "=" + customerToken + "; " + staffAccount.cookie + "=x",
	} {
		_, err := staffClient(staff, staffOrigin, cookie).GetMe(ctx, connect.NewRequest(&adminv1.GetMeRequest{}))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("admin-api with %s: err = %v, want Unauthenticated", name, err)
		}
	}
	for name, cookie := range map[string]string{
		"staff cookie":        staffAccount.cookie + "=" + staffToken,
		"staff token renamed": customerAccount.cookie + "=" + staffToken,
	} {
		_, err := customerv1connect.NewSessionServiceClient(cust.Client(), cust.URL, connect.WithProtoJSON(), connect.WithInterceptors(withHeaders(customerOrigin, cookie))).GetMe(ctx, connect.NewRequest(&customerv1.GetMeRequest{}))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("customer-api with %s: err = %v, want Unauthenticated", name, err)
		}
	}

	// Both sessions still work on their own surface.
	if _, err := sessionClient(cust, customerOrigin, customerToken).GetMe(ctx, connect.NewRequest(&customerv1.GetMeRequest{})); err != nil {
		t.Fatalf("customer session on customer-api: %v", err)
	}
	if _, err := staffClient(staff, staffOrigin, staffAccount.cookie+"="+staffToken).GetMe(ctx, connect.NewRequest(&adminv1.GetMeRequest{})); err != nil {
		t.Fatalf("staff session on admin-api: %v", err)
	}
}
