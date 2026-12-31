package tenancy

import (
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"

	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// API token scopes. A token acts for exactly one organization and only within its scopes.
const (
	ScopeOrgRead          = "org:read"
	ScopeAppsRead         = "apps:read"         // apps, runtimes and releases (ADR-0012)
	ScopeReleasesWrite    = "releases:write"    // register store builds and their runtimes
	ScopeArtifactsWrite   = "artifacts:write"   // upload update files (ADR-0013)
	ScopeRootsWrite       = "roots:write"       // upload signed trust roots (ADR-0014)
	ScopeUpdatesWrite     = "updates:write"     // draft updates and submit their signatures (ADR-0014)
	ScopeDeploymentsWrite = "deployments:write" // create deployments, prepare and publish signed steps (ADR-0015)
	ScopeDataRead         = "data:read"         // data schemas, revisions and resources (ADR-0028)
	ScopeDataWrite        = "data:write"        // create schemas, draft and sign revisions, upload resources (ADR-0028)
	ScopeStoreRead        = "store:read"        // store releases and production approval requests (ADR-0031)
	ScopeStoreWrite       = "store:write"       // report store results, ask for and use production approvals (ADR-0031)
	ScopeSymbolsWrite     = "symbols:write"     // upload source maps for readable stacks (ADR-0036 §19)
)

var knownScopes = []string{ScopeOrgRead, ScopeAppsRead, ScopeReleasesWrite, ScopeArtifactsWrite, ScopeRootsWrite, ScopeUpdatesWrite, ScopeDeploymentsWrite, ScopeDataRead, ScopeDataWrite, ScopeStoreRead, ScopeStoreWrite, ScopeSymbolsWrite}

// ErrUnauthenticated means the API token is missing, malformed, unknown,
// expired or revoked. The cases are not told apart.
var ErrUnauthenticated = errors.New("a valid API token is required")

// tokenPrefix marks PatchPilot API tokens so secret scanners can find leaked ones.
const tokenPrefix = "ppat_"

// API token lifetime bounds.
const (
	MinTokenTTL = 24 * time.Hour
	MaxTokenTTL = 365 * 24 * time.Hour
)

// APIToken describes a token; the secret itself is never stored or shown again.
type APIToken struct {
	ID         uuid.UUID
	Name       string
	Prefix     string // first characters, to recognise a token in lists and logs
	Scopes     []string
	CreatedBy  uuid.UUID
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt time.Time
	RevokedAt  time.Time
}

// NewAPIToken is a created token and its one-time secret.
type NewAPIToken struct {
	APIToken
	Token string
}

// TokenPrincipal is an authenticated API token.
type TokenPrincipal struct {
	TokenID uuid.UUID
	OrgID   uuid.UUID
	Scopes  []string
	// CreatedBy is the member who created the token; approvals compare people, not tokens.
	CreatedBy uuid.UUID
}

// CreateAPIToken issues an organization token with scopes and a lifetime.
func (s *Service) CreateAPIToken(ctx context.Context, identityID, orgID uuid.UUID, name string, scopes []string, ttl time.Duration) (NewAPIToken, error) {
	name, err := tokenName(name)
	if err != nil {
		return NewAPIToken{}, err
	}
	scopes, err = tokenScopes(scopes)
	if err != nil {
		return NewAPIToken{}, err
	}
	if ttl < MinTokenTTL || ttl > MaxTokenTTL {
		return NewAPIToken{}, fmt.Errorf("%w: token lifetime must be between 1 and 365 days", ErrInvalidArgument)
	}
	token := tokenPrefix + newToken()
	var out NewAPIToken
	err = s.withMember(ctx, identityID, orgID, authz.APITokensManage, "api_token.create", func(q *tenantstore.Queries, m member) error {
		row, err := q.InsertAPIToken(ctx, tenantstore.InsertAPITokenParams{
			OrgID: orgID, Name: name, Prefix: token[:len(tokenPrefix)+8], TokenHash: hashToken(token),
			Scopes: scopes, CreatedBy: identityID, TtlSeconds: ttl.Seconds(),
		})
		if err != nil {
			return fmt.Errorf("insert api token: %w", err)
		}
		out = NewAPIToken{APIToken{
			ID: row.ID, Name: name, Prefix: token[:len(tokenPrefix)+8], Scopes: scopes, CreatedBy: identityID,
			CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time,
		}, token}
		return audit(ctx, q, m, "api_token.create", "success", "api_token", row.ID)
	})
	return out, err
}

// ListAPITokens lists one page of the organization's tokens, newest first,
// including revoked ones, and the token for the next page ("" at the end).
func (s *Service) ListAPITokens(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]APIToken, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []APIToken
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.APITokensManage, "api_token.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListAPITokens(ctx, tenantstore.ListAPITokensParams{OrgID: orgID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list api tokens: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListAPITokensRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, APIToken{
				ID: r.ID, Name: r.Name, Prefix: r.Prefix, Scopes: r.Scopes, CreatedBy: r.CreatedBy,
				CreatedAt: r.CreatedAt.Time, ExpiresAt: r.ExpiresAt.Time, LastUsedAt: r.LastUsedAt.Time, RevokedAt: r.RevokedAt.Time,
			})
		}
		return nil
	})
	return out, next, err
}

// RevokeAPIToken stops a token from working immediately.
func (s *Service) RevokeAPIToken(ctx context.Context, identityID, orgID, tokenID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.APITokensManage, "api_token.revoke", func(q *tenantstore.Queries, m member) error {
		n, err := q.RevokeAPIToken(ctx, tenantstore.RevokeAPITokenParams{OrgID: orgID, TokenID: tokenID})
		if err != nil {
			return fmt.Errorf("revoke api token: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, m, "api_token.revoke", "success", "api_token", tokenID)
	})
}

// AuthenticateAPIToken resolves a presented token to its organization and scopes.
func (s *Service) AuthenticateAPIToken(ctx context.Context, token string) (TokenPrincipal, error) {
	if !strings.HasPrefix(token, tokenPrefix) || len(token) != len(tokenPrefix)+43 {
		return TokenPrincipal{}, ErrUnauthenticated
	}
	var p TokenPrincipal
	err := inPool(ctx, s.pool, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.api_token_hash", hex.EncodeToString(hashToken(token))); err != nil {
			return err
		}
		row, err := q.GetActiveAPIToken(ctx, hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnauthenticated
		}
		if err != nil {
			return fmt.Errorf("get api token: %w", err)
		}
		p = TokenPrincipal{TokenID: row.ID, OrgID: row.OrgID, Scopes: row.Scopes, CreatedBy: row.CreatedBy}
		if !row.NeedsTouch {
			return nil
		}
		if err := set(ctx, q, "app.org_id", row.OrgID.String()); err != nil {
			return err
		}
		return q.TouchAPIToken(ctx, tenantstore.TouchAPITokenParams{OrgID: row.OrgID, TokenID: row.ID})
	})
	if err == nil {
		opslog.SetActor(ctx, "api_token", p.TokenID)
		opslog.SetOrg(ctx, p.OrgID)
	}
	return p, err
}

// GetOrganizationWithToken returns the token's own organization if the token
// has org:read. Any other organization is NotFound.
func (s *Service) GetOrganizationWithToken(ctx context.Context, p TokenPrincipal, orgID uuid.UUID) (Organization, error) {
	if orgID != p.OrgID {
		return Organization{}, ErrNotFound
	}
	var out Organization
	err := inPool(ctx, s.pool, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
			return err
		}
		if !slices.Contains(p.Scopes, ScopeOrgRead) {
			return ErrPermissionDenied
		}
		row, err := q.GetOrganization(ctx, orgID)
		if err != nil {
			return notFound(err, "get organization")
		}
		out = Organization{row.ID, row.Name, row.CreatedAt.Time}
		return nil
	})
	return out, err
}

// inPool runs fn in a transaction without an identity context (API tokens).
func inPool(ctx context.Context, pool *pgxpool.Pool, fn func(q *tenantstore.Queries) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error { return fn(tenantstore.New(tx)) })
}

func tokenName(s string) (string, error) {
	n, err := orgName(s)
	if err != nil {
		return "", fmt.Errorf("%w: token name must be 1 to 100 characters without control characters", ErrInvalidArgument)
	}
	return n, nil
}

func tokenScopes(in []string) ([]string, error) {
	out := slices.Clone(in)
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one scope is required", ErrInvalidArgument)
	}
	for _, sc := range out {
		if !slices.Contains(knownScopes, sc) {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalidArgument, sc)
		}
	}
	return out, nil
}
