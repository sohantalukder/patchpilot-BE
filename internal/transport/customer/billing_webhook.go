package customer

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// ReceivePaddleWebhook stores a signed Paddle event once and queues it for
// the worker (ADR-0019 §6). Nothing here trusts the body before the signature checks out.
func (s server) ReceivePaddleWebhook(w http.ResponseWriter, r *http.Request, _ ReceivePaddleWebhookParams) {
	if s.pay == nil {
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "billing_unavailable", "Billing isn't set up on this server.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, billing.MaxWebhookBytes))
	if mbe := new(http.MaxBytesError); errors.As(err, &mbe) {
		httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "The body is over 1 MiB.")
		return
	}
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body couldn't be read.")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if err := s.pay.Verify(r); err != nil {
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "invalid_signature", "The Paddle-Signature header is missing, wrong or too old.")
		return
	}
	ev, err := billing.ParseEvent(body)
	if err == nil {
		err = s.pay.Admit(ev)
	}
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if err := s.orgs.RecordBillingEvent(r.Context(), ev, body); err != nil {
		s.Log.ErrorContext(r.Context(), "store billing event failed", "event_id", ev.ID, "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
		return
	}
	writeJSON(w, r, http.StatusOK, WebhookReceipt{EventId: ev.ID})
}
