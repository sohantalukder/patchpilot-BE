package customer

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

// apiTokenRPC implements customer.v1.ApiTokens.
type apiTokenRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.ApiTokensHandler = apiTokenRPC{}

func (h apiTokenRPC) rpc() organizationRPC { return organizationRPC(h) }

func (h apiTokenRPC) CreateApiToken(ctx context.Context, r *connect.Request[customerv1.CreateApiTokenRequest]) (*connect.Response[customerv1.CreateApiTokenResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CreateApiTokenRequest) (*customerv1.CreateApiTokenResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		// Bound days before multiplying, so a huge value cannot wrap into range.
		ttl := time.Duration(0)
		if d := m.GetLifetimeDays(); d >= 1 && d <= 365 {
			ttl = time.Duration(d) * 24 * time.Hour
		}
		tok, err := h.orgs.CreateAPIToken(ctx, me, orgID, m.GetName(), m.GetScopes(), ttl)
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateApiTokenResponse{Data: &customerv1.CreateApiTokenData{ApiToken: apiTokenToProto(tok.APIToken), Secret: tok.Token}}, nil
	})
}

func (h apiTokenRPC) ListApiTokens(ctx context.Context, r *connect.Request[customerv1.ListApiTokensRequest]) (*connect.Response[customerv1.ListApiTokensResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListApiTokensRequest) (*customerv1.ListApiTokensResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		toks, next, err := h.orgs.ListAPITokens(ctx, me, orgID, pageOf(m))
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListApiTokensResponse{Data: &customerv1.ListApiTokensData{NextPageToken: next}}
		for _, t := range toks {
			res.Data.ApiTokens = append(res.Data.ApiTokens, apiTokenToProto(t))
		}
		return res, nil
	})
}

func (h apiTokenRPC) RevokeApiToken(ctx context.Context, r *connect.Request[customerv1.RevokeApiTokenRequest]) (*connect.Response[customerv1.RevokeApiTokenResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.RevokeApiTokenRequest) (*customerv1.RevokeApiTokenResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		tokenID, err := parseID(m.GetApiTokenId())
		if err != nil {
			return nil, err
		}
		return &customerv1.RevokeApiTokenResponse{Data: &customerv1.RevokeApiTokenData{}}, h.orgs.RevokeAPIToken(ctx, me, orgID, tokenID)
	})
}

func apiTokenToProto(t tenancy.APIToken) *customerv1.ApiToken {
	ts := func(v time.Time) *timestamppb.Timestamp {
		if v.IsZero() {
			return nil
		}
		return timestamppb.New(v)
	}
	return &customerv1.ApiToken{
		Id: t.ID.String(), Name: t.Name, Prefix: t.Prefix, Scopes: t.Scopes, CreatedBy: t.CreatedBy.String(),
		CreateTime: ts(t.CreatedAt), ExpireTime: ts(t.ExpiresAt), LastUseTime: ts(t.LastUsedAt), RevokeTime: ts(t.RevokedAt),
	}
}
