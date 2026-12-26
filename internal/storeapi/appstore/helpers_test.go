package appstore_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

const bundleID = "com.example.app"

func newClient(t *testing.T) (*appstore.Client, *storetest.AppStore, string) {
	t.Helper()
	fake := storetest.NewAppStore(t)
	appID := fake.AddApp(bundleID)
	c, err := appstore.New(fake.IssuerID, fake.KeyID, fake.P8, appstore.WithTestServer(fake.URL, fake.Client))
	if err != nil {
		t.Fatal(err)
	}
	return c, fake, appID
}

// uploadBuild uploads and processes a build of version 1.2.0.
func uploadBuild(t *testing.T, c *appstore.Client, appID, number string) appstore.Build {
	t.Helper()
	ipa := bytes.Repeat([]byte{7}, 1000)
	id, err := c.UploadBuild(context.Background(), appstore.BuildUpload{AppID: appID, Version: "1.2.0", BuildNumber: number, FileName: "App.ipa", File: bytes.NewReader(ipa), Size: int64(len(ipa))}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.WaitForBuild(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
