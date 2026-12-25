//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func appClient(srv *httptest.Server, p person) customerv1connect.AppsClient {
	return customerv1connect.NewAppsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// newApp registers an app on both platforms as owner.
func newApp(t *testing.T, srv *httptest.Server, owner person, org, slug string) *customerv1.App {
	t.Helper()
	res, err := appClient(srv, owner).CreateApp(context.Background(), req(&customerv1.CreateAppRequest{
		OrganizationId: org, Name: "App " + slug, Slug: slug,
		Platforms: []*customerv1.AppPlatform{
			{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: "com.example." + strings.ReplaceAll(slug, "-", "")},
			{Platform: customerv1.Platform_PLATFORM_IOS, StoreId: "com.example." + strings.ReplaceAll(slug, "-", "")},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetApp()
}

// slugFor is a unique app slug: prefix, '-', 8 lowercase hex characters.
func slugFor(prefix string) string {
	return fmt.Sprintf("%s-%08x", prefix, rand.Uint32())
}

// mintToken creates an API token for org with scopes and returns its secret.
func mintToken(t *testing.T, srv *httptest.Server, owner person, org string, scopes ...string) string {
	t.Helper()
	res, err := tokenClient(srv, owner).CreateApiToken(context.Background(), req(&customerv1.CreateApiTokenRequest{
		OrganizationId: org, Name: "CLI", Scopes: scopes, LifetimeDays: 30,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetSecret()
}

// rest calls the REST API with an API token and decodes a JSON object answer.
func rest(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	httpReq, _ := http.NewRequest(method, srv.URL+path, r)
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")
	res, err := srv.Client().Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, out
	}
	// Every success is {data, meta} (ADR-0018); tests read data.
	meta, _ := out["meta"].(map[string]any)
	data, _ := out["data"].(map[string]any)
	if len(out) != 2 || data == nil || meta["requestId"] != res.Header.Get("X-Request-Id") || meta["requestId"] == "" {
		t.Fatalf("%s %s = %d %v, want {data, meta} with the request ID", method, path, res.StatusCode, out)
	}
	return res.StatusCode, data
}

// inputs are valid runtime inputs for platform; tweak changes them before use.
func inputs(platform string, tweak ...func(*fingerprint.Inputs)) fingerprint.Inputs {
	in := fingerprint.Inputs{
		Schema: 1, SDKProtocol: 1, Platform: platform, BuildVariant: "release",
		Framework: "react-native", FrameworkVersion: "0.89.1", Engine: "hermes", EngineVersion: "260318099.0.9",
		NewArchitecture: true, NativeModules: []string{"react-native-safe-area-context@5.6.0"},
		NativeLockDigest: strings.Repeat("a", 64), NativeSourceDigest: strings.Repeat("b", 64), ABIs: []string{},
	}
	if platform == fingerprint.Android {
		in.ABIs = []string{"arm64-v8a", "x86_64"}
	}
	for _, f := range tweak {
		f(&in)
	}
	return in
}

// release is a registerRelease body.
func release(platform, version, build string, in fingerprint.Inputs) map[string]any {
	return map[string]any{"platform": platform, "version": version, "build": build, "runtime": in}
}
