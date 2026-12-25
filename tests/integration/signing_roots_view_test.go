//go:build integration

package integration

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestMembersSeeSigningRootsReadOnly checks the console's keys view
// (ADR-0025): any member lists an app's root versions newest first with key
// IDs and roles, never public key material; other organizations' apps and
// unknown apps are NotFound.
func TestMembersSeeSigningRootsReadOnly(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, viewer, outsider := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "outsider")
	org := newOrgFor(t, orgClient(srv, owner), "Keys").GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	app := newApp(t, srv, owner, org, slugFor("keys")).GetId()
	other := newOrgFor(t, orgClient(srv, outsider), "Elsewhere").GetId()
	list := func(p person, org, app string) ([]*customerv1.SigningRoot, error) {
		res, err := appClient(srv, p).ListRoots(ctx, req(&customerv1.ListRootsRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetRoots(), nil
	}

	if roots, err := list(viewer, org, app); err != nil || len(roots) != 0 {
		t.Fatalf("before any root = %v, %v; want none", roots, err)
	}
	token := mintToken(t, srv, owner, org, "apps:read", "roots:write")
	v1, v2 := newTrust(t), newTrust(t)
	pushFirstRoot(t, srv, token, app, v1)
	rotation := envelope(t, signing.RootType, rootPayload(t, app, 2, yearFromNow(), v2), v1.root, v2.root)
	if code, body := rest(t, srv, "POST", "/v1/apps/"+app+"/roots", token, rotation); code != 201 {
		t.Fatalf("rotate = %d %v", code, body)
	}

	roots, err := list(viewer, org, app)
	if err != nil || len(roots) != 2 || roots[0].GetVersion() != 2 || !roots[0].GetCurrent() || roots[1].GetCurrent() {
		t.Fatalf("viewer's roots = %v, %v; want v2 (current) then v1", roots, err)
	}
	want := map[string]string{keyID(t, v2.root): "root", keyID(t, v2.content): "content", keyID(t, v2.deploy): "deployment"}
	for _, k := range roots[0].GetKeys() {
		if !slices.Equal(k.GetRoles(), []string{want[k.GetKeyId()]}) {
			t.Fatalf("key %s roles = %v, want [%s]", k.GetKeyId(), k.GetRoles(), want[k.GetKeyId()])
		}
		delete(want, k.GetKeyId())
	}
	if len(want) != 0 || roots[0].GetContentThreshold() != 1 || !slices.Equal(roots[0].GetDeploymentChannels(), []string{"production", "staging"}) || roots[0].GetExpireTime() == nil {
		t.Fatalf("v2 = %v; missing keys %v", roots[0], want)
	}
	pub, _ := signing.PublicKeyBase64(&v2.content.PublicKey)
	if strings.Contains(roots[0].String(), pub) {
		t.Fatal("the view returns public key material")
	}

	_, err = list(outsider, org, app)
	wantCode(t, "another organization's member", err, connect.CodeNotFound)
	_, err = list(outsider, other, app)
	wantCode(t, "app of another organization", err, connect.CodeNotFound)
	_, err = list(viewer, org, uuid.NewString())
	wantCode(t, "unknown app", err, connect.CodeNotFound)
}
