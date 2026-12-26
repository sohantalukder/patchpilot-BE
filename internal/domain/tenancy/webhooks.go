package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// ErrWebhooksOff means this server has no WEBHOOK_SECRET_KEY, so endpoints can't be added or rotated.
var ErrWebhooksOff = errors.New("alert webhooks are not configured on this server")

// MaxWebhookEndpoints is how many endpoints one organization may have.
const MaxWebhookEndpoints = 10

// WebhookEndpoint is an alert endpoint without its secret.
type WebhookEndpoint struct {
	ID              uuid.UUID
	URL             string
	EventTypes      []string
	SecretHint      string
	CreatedAt       time.Time
	SecretRotatedAt time.Time
}

// WebhookSecret is an endpoint with its signing secret, shown once.
type WebhookSecret struct {
	WebhookEndpoint
	Secret string
}

// WebhookDelivery is one row of an endpoint's delivery log.
type WebhookDelivery struct {
	ID              uuid.UUID
	EventType       string
	State           string // pending, sending, succeeded, failed
	Attempts        int
	StatusCode      int
	DurationMs      int
	Error           string
	ResponseSnippet string
	CreatedAt       time.Time
	LastAttemptAt   time.Time
	NextAttemptAt   time.Time // zero once succeeded or failed
}

// SetWebhooks turns alert webhooks on: secrets seals endpoint secrets, guard
// checks URLs. Without it, adding and rotating answer ErrWebhooksOff.
func (s *Service) SetWebhooks(secrets *sealing.Sealer, guard webhooks.Guard) {
	s.hookSecrets, s.hookGuard = secrets, guard
}

// CreateWebhook adds an endpoint for eventTypes and returns its secret once.
func (s *Service) CreateWebhook(ctx context.Context, identityID, orgID uuid.UUID, rawURL string, eventTypes []string) (WebhookSecret, error) {
	if s.hookSecrets == nil {
		return WebhookSecret{}, ErrWebhooksOff
	}
	u, err := s.hookGuard.CheckURL(rawURL)
	if err != nil {
		return WebhookSecret{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	types, err := webhooks.EventTypes(eventTypes)
	if err != nil {
		return WebhookSecret{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return WebhookSecret{}, err
	}
	secret := webhooks.NewSecret()
	out := WebhookSecret{WebhookEndpoint{ID: id, URL: u.String(), EventTypes: types, SecretHint: secret[:webhooks.SecretHintLen]}, secret}
	err = s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.create", func(q *tenantstore.Queries, m member) error {
		n, err := q.CountWebhookEndpoints(ctx, orgID)
		if err != nil {
			return fmt.Errorf("count webhooks: %w", err)
		}
		if n >= MaxWebhookEndpoints {
			return fmt.Errorf("%w: an organization can have %d webhook endpoints", ErrQuotaExceeded, MaxWebhookEndpoints)
		}
		at, err := q.InsertWebhookEndpoint(ctx, tenantstore.InsertWebhookEndpointParams{ID: id, OrgID: orgID, Url: out.URL, EventTypes: types,
			SecretSealed: s.hookSecrets.Seal([]byte(secret), id), SecretHint: out.SecretHint, CreatedBy: identityID})
		if err != nil {
			return fmt.Errorf("insert webhook: %w", err)
		}
		out.CreatedAt = at.Time
		return audit(ctx, q, m, "webhook.create", "success", "webhook", id)
	})
	return out, err
}

// ListWebhooks lists one page of the organization's endpoints, oldest first,
// and the token for the next page ("" at the end).
func (s *Service) ListWebhooks(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]WebhookEndpoint, string, error) {
	at, aid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []WebhookEndpoint
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListWebhookEndpoints(ctx, tenantstore.ListWebhookEndpointsParams{OrgID: orgID, AfterTime: at, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list webhooks: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListWebhookEndpointsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, WebhookEndpoint{ID: r.ID, URL: r.Url, EventTypes: r.EventTypes, SecretHint: r.SecretHint,
				CreatedAt: r.CreatedAt.Time, SecretRotatedAt: r.SecretRotatedAt.Time})
		}
		return nil
	})
	return out, next, err
}

// RotateWebhookSecret replaces an endpoint's secret at once and returns the new one.
func (s *Service) RotateWebhookSecret(ctx context.Context, identityID, orgID, endpointID uuid.UUID) (WebhookSecret, error) {
	if s.hookSecrets == nil {
		return WebhookSecret{}, ErrWebhooksOff
	}
	secret := webhooks.NewSecret()
	var out WebhookSecret
	err := s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.rotate", func(q *tenantstore.Queries, m member) error {
		r, err := q.RotateWebhookSecret(ctx, tenantstore.RotateWebhookSecretParams{OrgID: orgID, ID: endpointID,
			SecretSealed: s.hookSecrets.Seal([]byte(secret), endpointID), SecretHint: secret[:webhooks.SecretHintLen]})
		if err != nil {
			return notFound(err, "rotate webhook secret")
		}
		out = WebhookSecret{WebhookEndpoint{ID: r.ID, URL: r.Url, EventTypes: r.EventTypes, SecretHint: r.SecretHint,
			CreatedAt: r.CreatedAt.Time, SecretRotatedAt: r.SecretRotatedAt.Time}, secret}
		return audit(ctx, q, m, "webhook.rotate", "success", "webhook", endpointID)
	})
	return out, err
}

// DeleteWebhook removes an endpoint with its delivery log.
func (s *Service) DeleteWebhook(ctx context.Context, identityID, orgID, endpointID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.delete", func(q *tenantstore.Queries, m member) error {
		n, err := q.DeleteWebhookEndpoint(ctx, tenantstore.DeleteWebhookEndpointParams{OrgID: orgID, ID: endpointID})
		if err != nil {
			return fmt.Errorf("delete webhook: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, m, "webhook.delete", "success", "webhook", endpointID)
	})
}

// ListWebhookDeliveries returns one page of an endpoint's deliveries, newest
// first, and the token for the next page ("" at the end).
func (s *Service) ListWebhookDeliveries(ctx context.Context, identityID, orgID, endpointID uuid.UUID, p paging.Request) ([]WebhookDelivery, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []WebhookDelivery
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.deliveries", func(q *tenantstore.Queries, _ member) error {
		if err := endpointExists(ctx, q, orgID, endpointID); err != nil {
			return err
		}
		rows, err := q.ListWebhookDeliveries(ctx, tenantstore.ListWebhookDeliveriesParams{OrgID: orgID, EndpointID: endpointID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list webhook deliveries: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListWebhookDeliveriesRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			d := WebhookDelivery{ID: r.ID, EventType: r.Type, State: r.State, Attempts: int(r.Attempts), StatusCode: int(r.StatusCode.Int32),
				DurationMs: int(r.DurationMs.Int32), Error: r.Error.String, ResponseSnippet: r.ResponseSnippet.String,
				CreatedAt: r.CreatedAt.Time, LastAttemptAt: r.LastAttemptAt.Time}
			if r.State == "pending" || r.State == "sending" {
				d.NextAttemptAt = r.NextAttemptAt.Time
			}
			out = append(out, d)
		}
		return nil
	})
	return out, next, err
}

// SendTestWebhook queues a webhook.test event for one endpoint.
func (s *Service) SendTestWebhook(ctx context.Context, identityID, orgID, endpointID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.test", func(q *tenantstore.Queries, m member) error {
		if err := endpointExists(ctx, q, orgID, endpointID); err != nil {
			return err
		}
		ev, err := q.InsertWebhookEvent(ctx, tenantstore.InsertWebhookEventParams{OrgID: orgID, Type: webhooks.Test,
			Data: []byte(`{"message":"A test event from PatchPilot. Nothing happened."}`)})
		if err != nil {
			return fmt.Errorf("insert test event: %w", err)
		}
		if _, err := q.InsertWebhookDelivery(ctx, tenantstore.InsertWebhookDeliveryParams{OrgID: orgID, EndpointID: endpointID, EventID: ev}); err != nil {
			return fmt.Errorf("queue test event: %w", err)
		}
		return audit(ctx, q, m, "webhook.test", "success", "webhook", endpointID)
	})
}

// RedeliverWebhook queues a delivery's event again for the same endpoint,
// with the same event ID, as a new delivery with fresh attempts.
func (s *Service) RedeliverWebhook(ctx context.Context, identityID, orgID, deliveryID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "webhook.redeliver", func(q *tenantstore.Queries, m member) error {
		d, err := q.GetWebhookDeliveryEvent(ctx, tenantstore.GetWebhookDeliveryEventParams{OrgID: orgID, ID: deliveryID})
		if err != nil {
			return notFound(err, "get webhook delivery")
		}
		if _, err := q.InsertWebhookDelivery(ctx, tenantstore.InsertWebhookDeliveryParams{OrgID: orgID, EndpointID: d.EndpointID, EventID: d.EventID}); err != nil {
			return fmt.Errorf("queue redelivery: %w", err)
		}
		return audit(ctx, q, m, "webhook.redeliver", "success", "webhook", d.EndpointID)
	})
}

func endpointExists(ctx context.Context, q *tenantstore.Queries, orgID, endpointID uuid.UUID) error {
	ok, err := q.WebhookEndpointExists(ctx, tenantstore.WebhookEndpointExistsParams{OrgID: orgID, ID: endpointID})
	if err != nil {
		return fmt.Errorf("find webhook: %w", err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// WebhooksEnabled reports whether endpoints can be added and events delivered.
func (s *Service) WebhooksEnabled() bool { return s.hookSecrets != nil }
