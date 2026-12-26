package identity

import (
	"context"
	"net/url"
	"testing"
)

// "Use a different account" must show the IdP's login form even with a live
// IdP session, without making the sign-in a step-up.
func TestSwitchAccountAsksTheIdPForItsLoginForm(t *testing.T) {
	p := stepUpProvider(newFakeIdP(t))
	raw, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginSwitchAccount)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(raw)
	if got := q.Query(); got.Get("prompt") != "login" || got.Has("max_age") || got.Has("acr_values") {
		t.Fatalf("query = %v; want prompt=login, no max_age, no step-up acr", got)
	}
	svc := NewService(newMemStore(), stubProvider{}, CustomerTimeouts)
	if _, state, err := svc.StartLogin(context.Background(), "/", LoginSwitchAccount); err != nil || state == "" {
		t.Fatalf("start: %v", err)
	}
	for _, f := range svc.store.(*memStore).flows {
		if f.StepUp {
			t.Fatal("switching account was stored as a step-up")
		}
	}
}
