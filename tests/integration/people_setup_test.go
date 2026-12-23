//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// person is a signed-in test identity. Tests that are not about sign-in
// create identities and sessions through the real stores instead of driving
// Keycloak, so every org and role test has as many people as it needs.
type person struct {
	ID    uuid.UUID
	Email string
	Token string
}

func randomSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newPerson(t *testing.T, store identity.Store, name string) person {
	t.Helper()
	ctx := context.Background()
	email := name + "-" + randomSuffix() + "@example.test"
	id, err := store.UpsertIdentity(ctx, identity.Claims{Issuer: "https://idp.test", Subject: uuid.NewString(), Email: email, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	token := randomSuffix() + randomSuffix() + randomSuffix()
	if err := store.InsertSession(ctx, id, tokenHash(token), time.Now(), time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	return person{ID: id, Email: email, Token: token}
}

// newCustomer is a customer identity with a live customer session.
func newCustomer(t *testing.T, name string) person {
	return newPerson(t, authstore.NewIdentityStore(pool(t, customerURL)), name)
}

// newStaff is a staff identity with a live staff session.
func newStaff(t *testing.T, name string) person {
	return newPerson(t, staffstore.NewIdentityStore(pool(t, adminURL)), name)
}

func orgClient(srv *httptest.Server, p person) customerv1connect.OrganizationServiceClient {
	return customerv1connect.NewOrganizationServiceClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

func staffRolesClient(srv *httptest.Server, p person) adminv1connect.StaffServiceClient {
	return adminv1connect.NewStaffServiceClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

func req[T any](m *T) *connect.Request[T] { return connect.NewRequest(m) }

func wantCode(t *testing.T, what string, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Errorf("%s: err = %v, want %s", what, err, code)
	}
}

// countInOrg runs a count query as the schema owner inside org's tenant
// context: forced RLS applies to the owner too (ADR-0004).
func countInOrg(t *testing.T, org string, query string, args ...any) int {
	t.Helper()
	ctx := context.Background()
	var n int
	err := db.InTenantTx(ctx, pool(t, ownerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, query, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// testLimits is the real Valkey limiter with keys namespaced per test server,
// so one test's requests never count against another's limits.
func testLimits(t *testing.T) ratelimit.Checker {
	t.Helper()
	url := os.Getenv("PP_TEST_VALKEY_URL")
	if url == "" {
		t.Fatal("PP_TEST_VALKEY_URL not set; run `make integration`")
	}
	l, err := ratelimit.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	return namespaced{l, randomSuffix() + ":"}
}

type namespaced struct {
	c  ratelimit.Checker
	ns string
}

func (n namespaced) Allow(ctx context.Context, r ratelimit.Rule, key string) (ratelimit.Decision, error) {
	return n.c.Allow(ctx, r, n.ns+key)
}

// newStaffSessionFor gives an existing staff identity a fresh session (as if
// it had just re-authenticated).
func newStaffSessionFor(t *testing.T, p person) person {
	t.Helper()
	token := randomSuffix() + randomSuffix() + randomSuffix()
	if err := staffstore.NewIdentityStore(pool(t, adminURL)).InsertSession(context.Background(), p.ID, tokenHash(token), time.Now(), time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	p.Token = token
	return p
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
