package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

var frameworkNames = map[customerv1.Framework]string{
	customerv1.Framework_FRAMEWORK_REACT_NATIVE:         tenancy.FrameworkReactNative,
	customerv1.Framework_FRAMEWORK_FLUTTER:              "flutter",
	customerv1.Framework_FRAMEWORK_NATIVE:               "native",
	customerv1.Framework_FRAMEWORK_KOTLIN_MULTIPLATFORM: "kotlin_multiplatform",
}

func frameworkProto(name string) customerv1.Framework {
	for f, n := range frameworkNames {
		if n == name {
			return f
		}
	}
	return customerv1.Framework_FRAMEWORK_UNSPECIFIED
}

func (h appRPC) SetAppFramework(ctx context.Context, r *connect.Request[customerv1.SetAppFrameworkRequest]) (*connect.Response[customerv1.SetAppFrameworkResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetAppFrameworkRequest) (*customerv1.SetAppFrameworkResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.SetAppFramework(ctx, me, orgID, appID, frameworkNames[m.GetFramework()])
		if err != nil {
			return nil, err
		}
		return &customerv1.SetAppFrameworkResponse{Data: &customerv1.SetAppFrameworkData{App: appProto(a)}}, nil
	})
}

func (h appRPC) SetAppCountry(ctx context.Context, r *connect.Request[customerv1.SetAppCountryRequest]) (*connect.Response[customerv1.SetAppCountryResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetAppCountryRequest) (*customerv1.SetAppCountryResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.SetAppCountry(ctx, me, orgID, appID, m.GetRecordCountry())
		if err != nil {
			return nil, err
		}
		return &customerv1.SetAppCountryResponse{Data: &customerv1.SetAppCountryData{App: appProto(a)}}, nil
	})
}
