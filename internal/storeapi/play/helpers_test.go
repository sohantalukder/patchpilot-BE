package play_test

import (
	"context"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

const pkg = "com.example.app"

func newClient(t *testing.T) (*play.Client, *storetest.Play) {
	t.Helper()
	fake := storetest.NewPlay(t)
	fake.AddApp(pkg)
	c, err := play.New(context.Background(), storetest.ServiceAccountJSON(t), play.WithTestServer(fake.URL, fake.Client))
	if err != nil {
		t.Fatal(err)
	}
	return c, fake
}

func priority(p int64) *int64 { return &p }
