//go:build integration

package integration

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// The app lists page without gaps or repeats and search what the console
// shows: app names (and the platform filter), runtimes, releases, updates and
// deployments.
func TestCatalogListsPageAndSearch(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "Cato Catalog")
	org := newOrgFor(t, orgClient(srv, owner), "Catalog pages").GetId()
	ac := appClient(srv, owner)
	for i, name := range []string{"Zeta Pages", "alpha pages", "Beta"} {
		platforms := []*customerv1.AppPlatform{{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: "com.example.pages" + strconv.Itoa(i)}}
		if i == 0 {
			platforms[0].Platform = customerv1.Platform_PLATFORM_IOS
		}
		if _, err := ac.CreateApp(ctx, req(&customerv1.CreateAppRequest{OrganizationId: org, Name: name, Slug: slugFor("app"), Platforms: platforms})); err != nil {
			t.Fatal(err)
		}
	}
	listApps := func(platform customerv1.Platform) pageFn {
		return func(size int32, token, search string) ([]string, string, error) {
			res, err := ac.ListApps(ctx, req(&customerv1.ListAppsRequest{OrganizationId: org, PageSize: size, PageToken: token, Search: search, Platform: platform}))
			if err != nil {
				return nil, "", err
			}
			return ids(res.Msg.GetData().GetApps(), (*customerv1.App).GetName), res.Msg.GetData().GetNextPageToken(), nil
		}
	}
	checkPages(t, "apps", listApps(customerv1.Platform_PLATFORM_UNSPECIFIED), 3, map[string]int{"PAGES": 2, "beta": 1, "app-": 3})
	if names, _, _ := listApps(customerv1.Platform_PLATFORM_UNSPECIFIED)(200, "", ""); fmt.Sprint(names) != "[alpha pages Beta Zeta Pages]" {
		t.Errorf("apps by name = %v", names)
	}
	checkPages(t, "android apps", listApps(customerv1.Platform_PLATFORM_ANDROID), 2, map[string]int{"zeta": 0})

	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	for i, fw := range []string{"0.89.2", "0.89.3"} {
		in := inputs(fingerprint.Android, func(in *fingerprint.Inputs) { in.FrameworkVersion = fw })
		if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/releases", s.token, release("android", "2.0."+strconv.Itoa(i), strconv.Itoa(10+i), in)); code != 201 {
			t.Fatalf("register release = %d %v", code, b)
		}
	}
	update2, _, _ := signedUpdate(t, srv, s, "v2", 1)
	signedUpdate(t, srv, s, "v3", 1)
	createDeployment(t, srv, s, s.update, "production", 1000)
	createDeployment(t, srv, s, update2, "staging", 1000)

	checkPages(t, "runtimes", func(size int32, token, search string) ([]string, string, error) {
		res, err := ac.ListRuntimes(ctx, req(&customerv1.ListRuntimesRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetRuntimes(), (*customerv1.Runtime).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"0.89.2": 1, "RELEASE": 3, "%": 0})
	checkPages(t, "releases", func(size int32, token, search string) ([]string, string, error) {
		res, err := ac.ListReleases(ctx, req(&customerv1.ListReleasesRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetReleases(), (*customerv1.Release).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"2.0.": 2, "1.0.0": 1})
	checkPages(t, "updates", func(size int32, token, search string) ([]string, string, error) {
		res, err := ac.ListUpdates(ctx, req(&customerv1.ListUpdatesRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetUpdates(), (*customerv1.Update).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"2": 1, "signed": 3})
	dc := deploymentClient(srv, owner)
	checkPages(t, "deployments", func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListDeployments(ctx, req(&customerv1.ListDeploymentsRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetDeployments(), (*customerv1.Deployment).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 2, map[string]int{"STAGING": 1, "prod": 1})
}

// The data and store lists page and search: schemas (by name, newest major
// first), revisions, resources, store releases and store actions.
func TestDataAndStoreListsPageAndSearch(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "Dana Data")
	org := newOrgFor(t, orgClient(srv, owner), "Data pages").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	for _, sc := range []struct {
		name  string
		major int
	}{{"away", 1}, {"home", 2}} {
		if code, b := createSchema(t, srv, s, sc.name, sc.major, homeKeys); code != 201 {
			t.Fatalf("create schema = %d %v", code, b)
		}
	}
	signedData(t, srv, s, `{}`, nil)
	signedData(t, srv, s, `{}`, nil)
	if code, b := draftData(t, srv, s, `{}`, nil); code != 201 {
		t.Fatalf("draft data = %d %v", code, b)
	}
	dataResource(t, srv, s, "logo.png", "image/png", []byte("\x89PNG\r\n\x1a\n not really"))
	dataResource(t, srv, s, "strings.json", "application/json", []byte(`{"hello":"world"}`))

	dc := dataClient(srv, owner)
	schemas := func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListSchemas(ctx, req(&customerv1.ListSchemasRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetSchemas(), func(d *customerv1.DataSchema) string { return fmt.Sprintf("%s@%d", d.GetName(), d.GetMajor()) }),
			res.Msg.GetData().GetNextPageToken(), nil
	}
	checkPages(t, "schemas", schemas, 3, map[string]int{"HOME": 2, "away": 1})
	if order, _, _ := schemas(200, "", ""); fmt.Sprint(order) != "[away@1 home@2 home@1]" {
		t.Errorf("schemas = %v, want by name, newest major first", order)
	}
	checkPages(t, "revisions", func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListRevisions(ctx, req(&customerv1.ListRevisionsRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetRevisions(), func(r *customerv1.DataRevision) string { return strconv.Itoa(int(r.GetNumber())) }),
			res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"draft": 1, "home": 3, "2": 1})
	checkPages(t, "resources", func(size int32, token, search string) ([]string, string, error) {
		res, err := dc.ListResources(ctx, req(&customerv1.ListResourcesRequest{OrganizationId: org, AppId: s.app, PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetResources(), (*customerv1.DataResource).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 2, map[string]int{"PNG": 1, "image/": 1})

	app, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_REACT_NATIVE)
	orgID, appID := uuid.MustParse(org), uuid.MustParse(app.GetId())
	owners := pool(t, ownerURL)
	if err := execInTenant(owners, orgID, `INSERT INTO store_releases (org_id, app_id, platform, version, build, track, status, source, updated_at)
		SELECT $1, $2, 'android', '3.0.' || g, '30' || g, (ARRAY['production', 'beta', 'internal'])[g], 'completed', 'cli', now() - interval '1 hour'
		FROM generate_series(1, 3) g`, orgID, appID); err != nil {
		t.Fatal(err)
	}
	if err := execInTenant(owners, orgID, `INSERT INTO store_actions (org_id, app_id, platform, op, request, digest, production, approval_required, runner, state,
			requested_by_type, requested_by, requested_by_identity, expires_at, created_at)
		SELECT $1, $2, 'android', (ARRAY['complete', 'halt', 'resume'])[g], '\x7b7d', repeat('a', 64), false, false, 'worker', 'succeeded',
		       'identity', $3, $3, now() + interval '1 day', now() - interval '1 hour'
		FROM generate_series(1, 3) g`, orgID, appID, owner.ID); err != nil {
		t.Fatal(err)
	}
	stc := storeClient(srv, owner)
	checkPages(t, "store releases", func(size int32, token, search string) ([]string, string, error) {
		res, err := stc.ListStoreReleases(ctx, req(&customerv1.ListStoreReleasesRequest{OrganizationId: org, AppId: app.GetId(), PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetReleases(), (*customerv1.StoreRelease).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"BETA": 1, "android": 3, "302": 1})
	checkPages(t, "store actions", func(size int32, token, search string) ([]string, string, error) {
		res, err := stc.ListStoreActions(ctx, req(&customerv1.ListStoreActionsRequest{OrganizationId: org, AppId: app.GetId(), PageSize: size, PageToken: token, Search: search}))
		if err != nil {
			return nil, "", err
		}
		return ids(res.Msg.GetData().GetActions(), (*customerv1.StoreAction).GetId), res.Msg.GetData().GetNextPageToken(), nil
	}, 3, map[string]int{"halt": 1, "succeeded": 3})
}
