package authz

import "testing"

func TestMatrixDeniesByDefault(t *testing.T) {
	writes := []Permission{OrgUpdate, MembersManage, InvitationsManage, APITokensManage, AuditRead, AppsManage}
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
