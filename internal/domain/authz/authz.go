// Package authz is the central authorization model for customer organizations:
// roles, permissions and the role-to-permission matrix. Everything not listed
// is denied. Callers never compare role names themselves; they ask Can.
package authz

import "fmt"

// Role is a member's role in one organization (IMPLEMENTATION_PLAN.md §9).
type Role string

const (
	Owner          Role = "owner"
	Admin          Role = "admin"
	Developer      Role = "developer"
	ReleaseManager Role = "release_manager"
	Approver       Role = "approver"
	QA             Role = "qa"
	Viewer         Role = "viewer"
	Billing        Role = "billing"
)

// Permission is one action on an organization's resources.
type Permission string

const (
	OrgRead           Permission = "org.read"
	OrgUpdate         Permission = "org.update"
	MembersRead       Permission = "members.read"
	MembersManage     Permission = "members.manage"
	InvitationsManage Permission = "invitations.manage"
	APITokensManage   Permission = "api_tokens.manage"
	AuditRead         Permission = "audit.read"
	AppsRead          Permission = "apps.read"
	AppsManage        Permission = "apps.manage"
	// DeploymentsManage creates deployments, prepares steps, pauses and resumes (P5).
	DeploymentsManage Permission = "deployments.manage"
	// DeploymentsApprove approves or rejects deployments on protected channels (P5).
	DeploymentsApprove Permission = "deployments.approve"
	// BillingRead shows the plan, usage and invoices (P8).
	BillingRead Permission = "billing.read"
	// BillingManage starts checkouts, changes plans and opens the provider portal (P8).
	BillingManage Permission = "billing.manage"
	// SupportGrants lists and revokes support access grants; approving is for owners only (P9, ADR-0020).
	SupportGrants Permission = "support.grants"
	// OrgExport downloads the organization's data as an archive (P9, ADR-0025).
	OrgExport Permission = "org.export"
	// WebhooksManage adds, rotates, tests and deletes alert webhook endpoints and reads their deliveries (P9, ADR-0026).
	WebhooksManage Permission = "webhooks.manage"
	// DataRead shows data schemas, revisions and resources (P10, ADR-0028).
	DataRead Permission = "data.read"
	// DataWrite creates data schemas, revision drafts and resource uploads; signing stays in the CLI (P10, ADR-0028).
	DataWrite Permission = "data.write"
	// StoreRead shows store releases, store connections and production approval requests (P10.1, ADR-0031).
	StoreRead Permission = "store.read"
	// StoreManage reports store results and queues store actions with a stored key (P10.1, ADR-0031).
	StoreManage Permission = "store.manage"
	// StoreConnect saves, replaces and removes a stored store key and sets the production approval switch (P10.1, ADR-0031).
	StoreConnect Permission = "store.connect"
	// StoreApprove approves or rejects production store actions (P10.1, ADR-0031).
	StoreApprove Permission = "store.approve"
	// MonitoringRead shows an app's monitoring setup, issues and logs (P14, ADR-0036 §24).
	MonitoringRead Permission = "monitoring.read"
	// MonitoringSensitive shows user ID hashes, and later addresses, source and attachments; reads are audited (ADR-0036 §24).
	MonitoringSensitive Permission = "monitoring.sensitive"
	// IssuesManage resolves, ignores and reopens monitoring issues (ADR-0036 §24).
	IssuesManage Permission = "issues.manage"
)

var matrix = map[Role][]Permission{
	Owner:          {OrgRead, OrgUpdate, MembersRead, MembersManage, InvitationsManage, APITokensManage, AuditRead, AppsRead, AppsManage, DeploymentsManage, DeploymentsApprove, BillingRead, BillingManage, SupportGrants, OrgExport, WebhooksManage, DataRead, DataWrite, StoreRead, StoreManage, StoreConnect, StoreApprove, MonitoringRead, MonitoringSensitive, IssuesManage},
	Admin:          {OrgRead, OrgUpdate, MembersRead, MembersManage, InvitationsManage, APITokensManage, AuditRead, AppsRead, AppsManage, DeploymentsManage, DeploymentsApprove, BillingRead, SupportGrants, OrgExport, WebhooksManage, DataRead, DataWrite, StoreRead, StoreManage, StoreConnect, StoreApprove, MonitoringRead, MonitoringSensitive, IssuesManage},
	Developer:      {OrgRead, MembersRead, AppsRead, DataRead, DataWrite, StoreRead, MonitoringRead, MonitoringSensitive, IssuesManage},
	ReleaseManager: {OrgRead, MembersRead, AppsRead, DeploymentsManage, DataRead, StoreRead, StoreManage, MonitoringRead, IssuesManage},
	Approver:       {OrgRead, MembersRead, AppsRead, DeploymentsApprove, DataRead, StoreRead, StoreApprove, MonitoringRead},
	QA:             {OrgRead, MembersRead, AppsRead, DataRead, StoreRead, MonitoringRead},
	Viewer:         {OrgRead, MembersRead, AppsRead, DataRead, StoreRead, MonitoringRead},
	Billing:        {OrgRead, MembersRead, AppsRead, BillingRead, BillingManage, DataRead, StoreRead},
}

// Can reports whether role r grants p. Unknown roles and permissions are denied.
func (r Role) Can(p Permission) bool {
	for _, q := range matrix[r] {
		if q == p {
			return true
		}
	}
	return false
}

// CanAssign reports whether a member with role r may give or take away role
// target. Only owners manage owners; admins manage every other role.
func (r Role) CanAssign(target Role) bool {
	if !r.Can(MembersManage) {
		return false
	}
	return target != Owner || r == Owner
}

// ParseRole accepts only known roles.
func ParseRole(s string) (Role, error) {
	if _, ok := matrix[Role(s)]; !ok {
		return "", fmt.Errorf("unknown role %q", s)
	}
	return Role(s), nil
}

// Roles lists every role, for documentation and exhaustive tests.
func Roles() []Role {
	return []Role{Owner, Admin, Developer, ReleaseManager, Approver, QA, Viewer, Billing}
}
