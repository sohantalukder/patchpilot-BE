//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
)

// pageFn lists one page of a list: the IDs on it in order and the next page's token.
type pageFn func(size int32, token, search string) (ids []string, next string, err error)

// checkPages walks a list one row per page and checks it against one big
// page: the same rows in the same order, none twice, with a token on every
// page but the last. Then it checks how many rows each search finds, and that
// a bad token and an over-long search are refused.
func checkPages(t *testing.T, name string, list pageFn, want int, searches map[string]int) {
	t.Helper()
	all, next, err := list(200, "", "")
	if err != nil || next != "" || len(all) != want {
		t.Fatalf("%s: one page = %d rows, next %q, %v; want %d rows", name, len(all), next, err, want)
	}
	var walked []string
	token := ""
	for range want + 1 {
		ids, next, err := list(1, token, "")
		if err != nil {
			t.Fatalf("%s: page %d: %v", name, len(walked)+1, err)
		}
		walked = append(walked, ids...)
		if token = next; token == "" {
			break
		}
	}
	if !slices.Equal(walked, all) {
		t.Fatalf("%s: paged one at a time = %v, one page = %v", name, walked, all)
	}
	for search, n := range searches {
		if ids, _, err := list(200, "", search); err != nil || len(ids) != n {
			t.Errorf("%s: search %q = %d rows (%v), want %d", name, search, len(ids), err, n)
		}
	}
	_, _, err = list(10, "not-a-token", "")
	wantCode(t, name+": bad page token", err, connect.CodeInvalidArgument)
	_, _, err = list(10, "", fmt.Sprintf("%0101d", 0))
	wantCode(t, name+": search too long", err, connect.CodeInvalidArgument)
}

// requestAccess asks for support access to org as a support person.
func requestAccess(t *testing.T, staffSrv *httptest.Server, p person, org, purpose string) {
	t.Helper()
	if _, err := staffSupportClient(staffSrv, p).RequestAccess(context.Background(), req(&adminv1.RequestAccessRequest{OrganizationId: org, Purpose: purpose})); err != nil {
		t.Fatal(err)
	}
}

// ids collects the IDs of a page's rows.
func ids[T any](rows []T, id func(T) string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = id(r)
	}
	return out
}
