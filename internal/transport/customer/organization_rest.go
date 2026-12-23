package customer

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// GetOrganization serves the CLI/CI read of the token's own organization.
func (s server) GetOrganization(w http.ResponseWriter, r *http.Request, orgID openapi_types.UUID) {
	principal, err := s.orgs.AuthenticateAPIToken(r.Context(), bearer(r))
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	org, err := s.orgs.GetOrganizationWithToken(r.Context(), principal, orgID)
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(Organization{Id: org.ID, Name: org.Name, CreateTime: org.CreatedAt.UTC().Truncate(time.Second)})
}

// bearer returns the token from "Authorization: Bearer <token>" ("" otherwise).
func bearer(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func (s server) tokenError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, tenancy.ErrUnauthenticated):
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthenticated", tenancy.ErrUnauthenticated.Error())
	case errors.Is(err, tenancy.ErrNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, "not_found", "")
	case errors.Is(err, tenancy.ErrPermissionDenied):
		httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "This token lacks the required scope.")
	default:
		s.Log.ErrorContext(r.Context(), "api token request failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
	}
}
