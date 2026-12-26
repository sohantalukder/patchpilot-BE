package identity

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func stepUpProvider(idp *fakeIdP) *OIDCProvider {
	p := idp.provider()
	p.cfg.StepUpACR = "mfa"
	p.cfg.StepUpRequiresTwoFactor = true
	return p
}

func TestStepUpRequestsTheStepUpACROnlyOnReauth(t *testing.T) {
	p := stepUpProvider(newFakeIdP(t))
	p.cfg.TwoFactorSetupParams = url.Values{"kc_action": {"CONFIGURE_TOTP"}}
	for mode, want := range map[LoginMode][2]string{
		LoginNormal:         {"", ""},
		LoginReauth:         {"mfa", ""},
		LoginTwoFactorSetup: {"mfa", "CONFIGURE_TOTP"},
	} {
		raw, err := p.AuthCodeURL(context.Background(), "s", "n", "v", mode)
		if err != nil {
			t.Fatal(err)
		}
		q, _ := url.Parse(raw)
		if got := [2]string{q.Query().Get("acr_values"), q.Query().Get("kc_action")}; got != want {
			t.Errorf("mode %d: (acr_values, kc_action) = %q, want %q", mode, got, want)
		}
		if mode == LoginTwoFactorSetup && (q.Query().Has("max_age") || q.Query().Has("prompt")) {
			t.Errorf("setup: max_age %q prompt %q; want no forced sign-in", q.Query().Get("max_age"), q.Query().Get("prompt"))
		}
	}
}

func TestTwoFactorComesFromAMROrTheStepUpACR(t *testing.T) {
	idp := newFakeIdP(t)
	cases := []struct {
		acr  string
		amr  []string
		want bool
	}{
		{"", []string{"pwd"}, false},
		{"", []string{"pwd", "otp"}, true},
		{"", []string{"hwk"}, true},
		{"mfa", nil, true},
		{"1", nil, false},
	}
	for _, c := range cases {
		idp.claims["acr"], idp.claims["amr"] = c.acr, c.amr
		got, err := stepUpProvider(idp).Exchange(context.Background(), "code", "v", "n1")
		if err != nil || got.TwoFactor != c.want {
			t.Errorf("acr %q amr %v: two-factor = %v, err %v; want %v", c.acr, c.amr, got.TwoFactor, err, c.want)
		}
	}
}

// A sign-in without a second factor still works, but carries no auth_time, so
// every step-up check (approvals, exports, store keys) refuses it.
func TestStepUpKeepsAuthTimeOnlyForTheStepUpACR(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["auth_time"] = 1798000000
	for acr, keep := range map[string]bool{"mfa": true, "pwd": false, "": false} {
		idp.claims["acr"], idp.claims["amr"] = acr, []string{"pwd"}
		if acr == "" {
			idp.claims["amr"] = []string{"pwd", "otp"}
			keep = true
		}
		c, err := stepUpProvider(idp).Exchange(context.Background(), "code", "v", "n1")
		if err != nil {
			t.Fatalf("acr %q: sign-in refused: %v", acr, err)
		}
		if got := !c.AuthTime.IsZero(); got != keep {
			t.Errorf("acr %q: auth_time kept = %v, want %v", acr, got, keep)
		}
	}
}

func TestAccountModesOpenTheConfiguredIdPForm(t *testing.T) {
	p := newFakeIdP(t).provider()
	p.cfg.AccountActions = map[string]url.Values{"password": {"kc_action": {"UPDATE_PASSWORD"}}}
	raw, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginChangePassword)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(raw)
	if q.Query().Get("kc_action") != "UPDATE_PASSWORD" || q.Query().Has("prompt") {
		t.Fatalf("password change URL = %s", raw)
	}
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginChangeEmail); !errors.Is(err, ErrActionUnavailable) {
		t.Fatalf("unconfigured email change: err = %v", err)
	}
	normal, _ := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginNormal)
	if strings.Contains(normal, "kc_action") {
		t.Fatal("an ordinary sign-in carried an account action")
	}
}

func TestExchangeReadsUsername(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["preferred_username"] = "dev-customer"
	c, err := idp.provider().Exchange(context.Background(), "code", "v", "n1")
	if err != nil || c.Username != "dev-customer" {
		t.Fatalf("username = %q, err %v", c.Username, err)
	}
}
