package customer

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

var roleToProto = map[authz.Role]customerv1.Role{
	authz.Owner:          customerv1.Role_ROLE_OWNER,
	authz.Admin:          customerv1.Role_ROLE_ADMIN,
	authz.Developer:      customerv1.Role_ROLE_DEVELOPER,
	authz.ReleaseManager: customerv1.Role_ROLE_RELEASE_MANAGER,
	authz.Approver:       customerv1.Role_ROLE_APPROVER,
	authz.QA:             customerv1.Role_ROLE_QA,
	authz.Viewer:         customerv1.Role_ROLE_VIEWER,
	authz.Billing:        customerv1.Role_ROLE_BILLING,
}

// roleFromProto returns "" for ROLE_UNSPECIFIED and unknown values; the
// domain rejects "" as an unknown role.
func roleFromProto(r customerv1.Role) string {
	for k, v := range roleToProto {
		if v == r {
			return string(k)
		}
	}
	return ""
}

func orgToProto(o tenancy.MyOrganization) *customerv1.Organization {
	return &customerv1.Organization{Id: o.ID.String(), Name: o.Name, CreateTime: timestamppb.New(o.CreatedAt), MyRole: roleToProto[o.Role], DeleteTime: optTimestamp(o.DeleteAfter)}
}

func memberToProto(m tenancy.Member) *customerv1.Member {
	return &customerv1.Member{
		Id: m.ID.String(), IdentityId: m.IdentityID.String(), Role: roleToProto[m.Role],
		Email: m.Email, DisplayName: m.DisplayName, JoinTime: timestamppb.New(m.JoinedAt),
	}
}

func invitationToProto(i tenancy.Invitation) *customerv1.Invitation {
	return &customerv1.Invitation{Id: i.ID.String(), Email: i.Email, Role: roleToProto[i.Role], ExpireTime: timestamppb.New(i.ExpiresAt)}
}

func auditToProto(e tenancy.AuditEvent) *customerv1.AuditEvent {
	return &customerv1.AuditEvent{
		Id: e.ID.String(), OccurTime: timestamppb.New(e.OccurredAt), Action: e.Action, Outcome: e.Outcome,
		ActorType: e.ActorType, ActorId: e.ActorID.String(), ActorName: e.ActorName, TargetType: e.TargetType, TargetId: e.TargetID.String(),
		RequestId: e.RequestID,
	}
}
