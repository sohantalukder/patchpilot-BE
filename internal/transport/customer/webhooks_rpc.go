package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

// webhooksRPC implements customer.v1.Webhooks (ADR-0026).
type webhooksRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.WebhooksHandler = webhooksRPC{}

func (h webhooksRPC) ListWebhooks(ctx context.Context, r *connect.Request[customerv1.ListWebhooksRequest]) (*connect.Response[customerv1.ListWebhooksResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListWebhooksRequest) (*customerv1.ListWebhooksResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListWebhooks(ctx, me, orgID, pageOf(m))
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListWebhooksData{NextPageToken: next, EventTypes: webhooks.Types, Enabled: h.orgs.WebhooksEnabled()}
		for _, w := range list {
			data.Webhooks = append(data.Webhooks, webhookToProto(w))
		}
		return &customerv1.ListWebhooksResponse{Data: data}, nil
	})
}

func (h webhooksRPC) CreateWebhook(ctx context.Context, r *connect.Request[customerv1.CreateWebhookRequest]) (*connect.Response[customerv1.CreateWebhookResponse], error) {
	opslog.OmitResponseBody(ctx) // the secret
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateWebhookRequest) (*customerv1.CreateWebhookResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		w, err := h.orgs.CreateWebhook(ctx, me, orgID, m.GetUrl(), m.GetEventTypes())
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateWebhookResponse{Data: &customerv1.WebhookSecretData{Webhook: webhookToProto(w.WebhookEndpoint), Secret: w.Secret}}, nil
	})
}

func (h webhooksRPC) RotateWebhookSecret(ctx context.Context, r *connect.Request[customerv1.RotateWebhookSecretRequest]) (*connect.Response[customerv1.RotateWebhookSecretResponse], error) {
	opslog.OmitResponseBody(ctx) // the secret
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RotateWebhookSecretRequest) (*customerv1.RotateWebhookSecretResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetWebhookId())
		if err != nil {
			return nil, err
		}
		w, err := h.orgs.RotateWebhookSecret(ctx, me, orgID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.RotateWebhookSecretResponse{Data: &customerv1.WebhookSecretData{Webhook: webhookToProto(w.WebhookEndpoint), Secret: w.Secret}}, nil
	})
}

func (h webhooksRPC) DeleteWebhook(ctx context.Context, r *connect.Request[customerv1.DeleteWebhookRequest]) (*connect.Response[customerv1.DeleteWebhookResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteWebhookRequest) (*customerv1.DeleteWebhookResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetWebhookId())
		if err != nil {
			return nil, err
		}
		return &customerv1.DeleteWebhookResponse{Data: &customerv1.DeleteWebhookData{}}, h.orgs.DeleteWebhook(ctx, me, orgID, id)
	})
}

func (h webhooksRPC) ListWebhookDeliveries(ctx context.Context, r *connect.Request[customerv1.ListWebhookDeliveriesRequest]) (*connect.Response[customerv1.ListWebhookDeliveriesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListWebhookDeliveriesRequest) (*customerv1.ListWebhookDeliveriesResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetWebhookId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListWebhookDeliveries(ctx, me, orgID, id, pageOf(m))
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListWebhookDeliveriesData{NextPageToken: next}
		for _, d := range list {
			data.Deliveries = append(data.Deliveries, &customerv1.WebhookDelivery{
				Id: d.ID.String(), EventType: d.EventType, State: d.State, Attempts: int32(d.Attempts), StatusCode: int32(d.StatusCode),
				DurationMs: int32(d.DurationMs), Error: d.Error, ResponseSnippet: d.ResponseSnippet, CreateTime: optTimestamp(d.CreatedAt),
				LastAttemptTime: optTimestamp(d.LastAttemptAt), NextAttemptTime: optTimestamp(d.NextAttemptAt),
			})
		}
		return &customerv1.ListWebhookDeliveriesResponse{Data: data}, nil
	})
}

func (h webhooksRPC) SendTestWebhook(ctx context.Context, r *connect.Request[customerv1.SendTestWebhookRequest]) (*connect.Response[customerv1.SendTestWebhookResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SendTestWebhookRequest) (*customerv1.SendTestWebhookResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetWebhookId())
		if err != nil {
			return nil, err
		}
		return &customerv1.SendTestWebhookResponse{Data: &customerv1.SendTestWebhookData{}}, h.orgs.SendTestWebhook(ctx, me, orgID, id)
	})
}

func (h webhooksRPC) RedeliverWebhook(ctx context.Context, r *connect.Request[customerv1.RedeliverWebhookRequest]) (*connect.Response[customerv1.RedeliverWebhookResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RedeliverWebhookRequest) (*customerv1.RedeliverWebhookResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetDeliveryId())
		if err != nil {
			return nil, err
		}
		return &customerv1.RedeliverWebhookResponse{Data: &customerv1.RedeliverWebhookData{}}, h.orgs.RedeliverWebhook(ctx, me, orgID, id)
	})
}

func parseIDs(org, id string) (uuid.UUID, uuid.UUID, error) {
	orgID, err := parseID(org)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	other, err := parseID(id)
	return orgID, other, err
}

func webhookToProto(w tenancy.WebhookEndpoint) *customerv1.Webhook {
	return &customerv1.Webhook{Id: w.ID.String(), Url: w.URL, EventTypes: w.EventTypes, SecretHint: w.SecretHint,
		CreateTime: optTimestamp(w.CreatedAt), RotateTime: optTimestamp(w.SecretRotatedAt)}
}
