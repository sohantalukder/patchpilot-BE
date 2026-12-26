package customer

import (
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
	writeJSON(w, r, http.StatusOK, Organization{Id: org.ID, Name: org.Name, CreateTime: org.CreatedAt.UTC().Truncate(time.Second)})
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
		// A security event (ASVS V16.3.1); the token itself is never logged.
		s.Log.WarnContext(r.Context(), "api token rejected", "event", "security.api_token_rejected", "presented", bearer(r) != "")
		w.Header().Set("WWW-Authenticate", "Bearer")
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthenticated", tenancy.ErrUnauthenticated.Error())
	case errors.Is(err, tenancy.ErrNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, "not_found", "")
	case errors.Is(err, tenancy.ErrPermissionDenied):
		s.Log.WarnContext(r.Context(), "api token lacks scope", "event", "security.api_token_forbidden")
		httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "This token lacks the required scope.")
	case errors.Is(err, tenancy.ErrReactNativeOnly):
		httpx.WriteProblem(w, r, http.StatusConflict, "react_native_only", err.Error())
	default:
		s.Log.ErrorContext(r.Context(), "api token request failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
	}
}
