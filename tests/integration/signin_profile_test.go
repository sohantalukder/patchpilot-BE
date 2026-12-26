//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

func customerProfileAPI(t *testing.T) string {
	return idpURL(t) + "/realms/" + customerRealm + "/account"
}

// profileServer keeps each session's Keycloak refresh token, sealed, so name
// and username are edited in place (ADR-0003 amendment 3d).
func profileServer(t *testing.T) *httptest.Server {
	t.Helper()
	sealer, err := sealing.New("idp-refresh-token-key-local-dev-only-01", "patchpilot idp refresh token v1")
	if err != nil {
		t.Fatal(err)
	}
	return customerServerWith(t, testLimits(t), func(s *identity.Service) {
		idp := identity.NewOIDCProvider(config.OIDC{IssuerURL: idpURL(t) + "/realms/" + customerRealm, ClientID: customerApp,
			ClientSecret: customerApp + "-local-dev-only", RedirectURL: customerCB, ProfileAPIURL: customerProfileAPI(t)})
		s.EnableProfileEditing(identity.ProfileEditing{Provider: idp, Store: authstore.NewIdentityStore(pool(t, customerURL)), Sealer: sealer})
	})
}

func TestProfileIsEditedInPlaceWithTheSessionsRefreshToken(t *testing.T) {
	ctx := context.Background()
	srv := profileServer(t)
	who := signIn(t, srv, "/")
	c := sessionClient(srv, customerOrigin, who.Token)

	me, err := c.GetMe(ctx, req(&customerv1.GetMeRequest{}))
	if err != nil || !me.Msg.GetData().GetAccount().GetEditProfileInline() {
		t.Fatalf("GetMe = %v, %v; want edit_profile_inline", me, err)
	}
	got, err := c.GetProfile(ctx, req(&customerv1.GetProfileRequest{}))
	if err != nil || got.Msg.GetData().GetUsername() != customerAccount.username {
		t.Fatalf("GetProfile = %v, %v", got, err)
	}
	orig := got.Msg.GetData()
	t.Cleanup(func() {
		_, _ = sessionClient(srv, customerOrigin, signIn(t, srv, "/").Token).UpdateProfile(ctx, req(&customerv1.UpdateProfileRequest{Profile: orig}))
	})

	saved, err := c.UpdateProfile(ctx, req(&customerv1.UpdateProfileRequest{Profile: &customerv1.Profile{FirstName: "Renamed", LastName: orig.GetLastName(), Username: orig.GetUsername()}}))
	if err != nil || saved.Msg.GetData().GetFirstName() != "Renamed" {
		t.Fatalf("UpdateProfile = %v, %v", saved, err)
	}
	if me, _ := c.GetMe(ctx, req(&customerv1.GetMeRequest{})); me.Msg.GetData().GetDisplayName() != "Renamed "+orig.GetLastName() {
		t.Fatalf("display name after the change = %q", me.Msg.GetData().GetDisplayName())
	}

	_, err = c.UpdateProfile(ctx, req(&customerv1.UpdateProfileRequest{Profile: &customerv1.Profile{FirstName: "x", LastName: "y", Username: customer2FAAccount.username}}))
	wantCode(t, "a taken username", err, connect.CodeInvalidArgument)

	// Signing out deletes the token with the session (migration 00031's trigger).
	if _, err := c.Logout(ctx, req(&customerv1.LogoutRequest{})); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool(t, customerURL).QueryRow(ctx, `SELECT count(*) FROM auth.idp_refresh_tokens t JOIN auth.sessions s ON s.id = t.session_id WHERE s.token_hash = $1`, tokenHash(who.Token)).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatal("the refresh token outlived its session")
	}
}
