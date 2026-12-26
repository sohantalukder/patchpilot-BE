package authz

import "testing"

func TestMatrixDeniesByDefault(t *testing.T) {
	writes := []Permission{OrgUpdate, MembersManage, InvitationsManage, APITokensManage, AuditRead, AppsManage, SupportGrants, OrgExport, WebhooksManage}
	for _, r := range Roles() {
		if !r.Can(OrgRead) || !r.Can(MembersRead) || !r.Can(AppsRead) {
			t.Errorf("%s must read its organization, members and apps", r)
		}
		for _, p := range writes {
			if want := r == Owner || r == Admin; r.Can(p) != want {
				t.Errorf("%s.Can(%s) = %v, want %v", r, p, r.Can(p), want)
			}
		}
	}
	for _, r := range Roles() {
		manage := r == Owner || r == Admin || r == ReleaseManager
		approve := r == Owner || r == Admin || r == Approver
		if r.Can(DeploymentsManage) != manage || r.Can(DeploymentsApprove) != approve {
			t.Errorf("%s: deployments manage %v approve %v, want %v %v", r, r.Can(DeploymentsManage), r.Can(DeploymentsApprove), manage, approve)
		}
	}
	for _, r := range Roles() {
		read := r == Owner || r == Admin || r == Billing
		manage := r == Owner || r == Billing
		if r.Can(BillingRead) != read || r.Can(BillingManage) != manage {
			t.Errorf("%s: billing read %v manage %v, want %v %v", r, r.Can(BillingRead), r.Can(BillingManage), read, manage)
		}
	}
	for _, r := range Roles() {
		write := r == Owner || r == Admin || r == Developer
		if !r.Can(DataRead) || r.Can(DataWrite) != write {
			t.Errorf("%s: data read %v write %v, want true %v", r, r.Can(DataRead), r.Can(DataWrite), write)
		}
	}
	for _, r := range Roles() {
		manage := r == Owner || r == Admin || r == ReleaseManager
		connect := r == Owner || r == Admin
		if !r.Can(StoreRead) || r.Can(StoreManage) != manage || r.Can(StoreConnect) != connect || r.Can(StoreApprove) != r.Can(DeploymentsApprove) {
			t.Errorf("%s: store read %v manage %v connect %v approve %v, want true %v %v %v", r, r.Can(StoreRead), r.Can(StoreManage),
				r.Can(StoreConnect), r.Can(StoreApprove), manage, connect, r.Can(DeploymentsApprove))
		}
	}
	if Role("superuser").Can(OrgRead) || Owner.Can("everything") {
		t.Fatal("unknown roles and permissions must be denied")
	}
}

func TestOnlyOwnersAssignOwner(t *testing.T) {
	if !Owner.CanAssign(Owner) || Admin.CanAssign(Owner) || !Admin.CanAssign(Viewer) || Developer.CanAssign(Viewer) {
		t.Fatal("assignment rules wrong")
	}
}

func TestParseRole(t *testing.T) {
	for _, r := range Roles() {
		if got, err := ParseRole(string(r)); err != nil || got != r {
			t.Errorf("ParseRole(%q) = %q, %v", r, got, err)
		}
	}
	for _, bad := range []string{"", "OWNER", "root", "owner "} {
		if _, err := ParseRole(bad); err == nil {
			t.Errorf("ParseRole(%q) accepted", bad)
		}
	}
}
