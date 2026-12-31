//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// testStoreKeys seals store keys as customer-api and the worker do in the test environment.
func testStoreKeys(t *testing.T) *sealing.Sealer {
	t.Helper()
	c, err := config.LoadStore(func(k string) string {
		return map[string]string{"STORE_CREDENTIAL_KEY": "store-credentials-key-local-dev-only-0001"}[k]
	}, config.Test)
	if err != nil {
		t.Fatal(err)
	}
	s, err := storerelease.NewSealer(c.CredentialKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func storeClient(srv *httptest.Server, p person) customerv1connect.StoreClient {
	return customerv1connect.NewStoreClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// fakeStores are the fake Google Play and App Store Connect servers the
// worker's store clients talk to in these tests. Nothing reaches Google or Apple.
type fakeStores struct {
	play     *storetest.Play
	appStore *storetest.AppStore
}

func newFakeStores(t *testing.T) fakeStores {
	return fakeStores{play: storetest.NewPlay(t), appStore: storetest.NewAppStore(t)}
}

func (f fakeStores) clients() storerelease.Clients {
	return storerelease.Clients{
		Play:     []play.Option{play.WithTestServer(f.play.URL, f.play.Client)},
		AppStore: []appstore.Option{appstore.WithTestServer(f.appStore.URL, f.appStore.Client)},
	}
}

// appStoreKey is the fake App Store's API key, as a dashboard upload.
func (f fakeStores) appStoreKey() *customerv1.AppStoreKey {
	return &customerv1.AppStoreKey{IssuerId: f.appStore.IssuerID, KeyId: f.appStore.KeyID, P8: f.appStore.P8}
}

// startStoreWorker runs the real worker with store jobs against the fakes until the test ends.
func startStoreWorker(t *testing.T, f fakeStores) {
	t.Helper()
	c, err := worker.New(pool(t, workerURL), testStore(t, "pp-worker"), testMonitorStore(t), nil, worker.Webhooks{}, worker.EmailAlerts{}, worker.ContactMail{},
		worker.Store{Keys: testStoreKeys(t), Clients: f.clients()}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Stop(ctx)
	})
}

// storeApp is an app of framework with both platforms; its store ID is "com.example.<slug without dashes>".
func storeApp(t *testing.T, srv *httptest.Server, owner person, org string, framework customerv1.Framework) (*customerv1.App, string) {
	t.Helper()
	slug := slugFor("store")
	storeID := "com.example." + strings.ReplaceAll(slug, "-", "")
	res, err := appClient(srv, owner).CreateApp(context.Background(), req(&customerv1.CreateAppRequest{
		OrganizationId: org, Name: "Store " + slug, Slug: slug, Framework: framework,
		Platforms: []*customerv1.AppPlatform{
			{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: storeID},
			{Platform: customerv1.Platform_PLATFORM_IOS, StoreId: storeID},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetApp(), storeID
}

// connection waits until a platform's connection satisfies done.
func connection(t *testing.T, srv *httptest.Server, p person, org, app string, platform customerv1.Platform, done func(*customerv1.StoreConnection) bool) *customerv1.StoreConnection {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		res, err := storeClient(srv, p).ListStoreConnections(context.Background(), req(&customerv1.ListStoreConnectionsRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range res.Msg.GetData().GetConnections() {
			if c.GetPlatform() == platform && done(c) {
				return c
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("connection never got there: %v", res.Msg.GetData().GetConnections())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// storeAction waits until an action request reaches a final state.
func storeAction(t *testing.T, srv *httptest.Server, p person, org, app, id string) *customerv1.StoreAction {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		res, err := storeClient(srv, p).ListStoreActions(context.Background(), req(&customerv1.ListStoreActionsRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range res.Msg.GetData().GetActions() {
			if a.GetId() == id && (a.GetState() == "succeeded" || a.GetState() == "failed") {
				return a
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("action %s never finished: %v", id, res.Msg.GetData().GetActions())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// storeReleases lists an app's store releases through the dashboard.
func storeReleases(t *testing.T, srv *httptest.Server, p person, org, app string) []*customerv1.StoreRelease {
	t.Helper()
	res, err := storeClient(srv, p).ListStoreReleases(context.Background(), req(&customerv1.ListStoreReleasesRequest{OrganizationId: org, AppId: app}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetReleases()
}

func findRelease(list []*customerv1.StoreRelease, track, build string) *customerv1.StoreRelease {
	for _, r := range list {
		if r.GetTrack() == track && r.GetBuild() == build {
			return r
		}
	}
	return nil
}

// report is a CLI report of a store change.
func report(event, platform, version, build, track, status string) map[string]any {
	return map[string]any{"event": event, "platform": platform, "version": version, "build": build, "track": track, "status": status}
}
