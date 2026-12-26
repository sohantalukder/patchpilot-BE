package appstore_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

func TestRateLimitIsRetried(t *testing.T) {
	c, fake, appID := newClient(t)
	fake.RateLimitNext(2)
	got, err := c.AppID(context.Background(), bundleID)
	if err != nil || got != appID {
		t.Fatalf("AppID = %q, %v", got, err)
	}
	if fake.Calls() != 3 {
		t.Fatalf("calls = %d, want 3", fake.Calls())
	}
}

func TestRateLimitGivesUpAfterFourTries(t *testing.T) {
	c, fake, _ := newClient(t)
	fake.RateLimitNext(10)
	_, err := c.AppID(context.Background(), bundleID)
	var ae *appstore.APIError
	if !errors.As(err, &ae) || ae.Status != 429 || fake.Calls() != 4 {
		t.Fatalf("err = %v after %d calls", err, fake.Calls())
	}
}

func TestAppIDNeedsAnExactBundleID(t *testing.T) {
	c, fake, _ := newClient(t)
	fake.AddApp("com.example.app.widget")
	if _, err := c.AppID(context.Background(), "com.example"); !errors.Is(err, appstore.ErrAppNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestARefusedKeyIsABadCredentialAndTheTokenIsNotInTheError(t *testing.T) {
	_, fake, _ := newClient(t)
	other, err := appstore.New(fake.IssuerID, "OTHERKEY", fake.P8, appstore.WithTestServer(fake.URL, fake.Client))
	if err != nil {
		t.Fatal(err)
	}
	_, err = other.AppID(context.Background(), bundleID)
	if !errors.Is(err, appstore.ErrBadCredential) || strings.Contains(err.Error(), "eyJ") {
		t.Fatalf("err = %v", err)
	}
}
