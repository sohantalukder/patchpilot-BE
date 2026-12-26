package identity

import (
	"context"
	"time"
)

// Claims are the verified ID token facts the service keeps.
type Claims struct {
	Issuer  string
	Subject string
	Email   string // empty unless the IdP marks it verified
	Name    string
	// AuthTime is the ID token's auth_time; zero when absent, and zero when a
	// step-up ACR is configured but this sign-in proved no second factor.
	AuthTime time.Time
	// TwoFactor: the ID token's amr names a second factor, or its acr is the
	// step-up ACR.
	TwoFactor bool
	// Username is the IdP's preferred_username.
	Username string
	// RefreshToken is not a claim: the token response's refresh token, kept
	// only when profile editing is on (config.OIDC.ProfileAPIURL). A secret.
	RefreshToken string
}

// LoginMode is what a sign-in is for.
type LoginMode int

const (
	// LoginNormal is an ordinary sign-in; a live IdP session may be reused.
	LoginNormal LoginMode = iota
	// LoginReauth (step-up) makes the IdP authenticate again even with a live
	// session (max_age=0, prompt=login) and asks for the step-up ACR if set.
	LoginReauth
	// LoginTwoFactorSetup is a step-up that also runs the IdP's authenticator
	// setup (the configured setup parameters), so the person can turn on 2FA.
	LoginTwoFactorSetup
	// LoginEditProfile, LoginChangeEmail and LoginChangePassword open the
	// IdP's own form for that change (its configured account-action
	// parameters); the IdP decides whether to ask for the password first.
	LoginEditProfile
	LoginChangeEmail
	LoginChangePassword
	// LoginSignUp opens the IdP's registration form (OIDC prompt=create); the
	// new account then signs in like any other.
	LoginSignUp
	// LoginSwitchAccount shows the IdP's login form even with a live IdP
	// session (OIDC prompt=login), so the person can sign in as someone else.
	// It is an ordinary sign-in, not a step-up.
	LoginSwitchAccount
)

// accountAction is the config key of each account-change mode.
var accountAction = map[LoginMode]string{LoginEditProfile: "profile", LoginChangeEmail: "email", LoginChangePassword: "password"}

// Provider is the IdP boundary: building the authorization URL and turning a
// code into verified claims. OIDCProvider is the real one; tests use doubles.
type Provider interface {
	// AuthCodeURL builds the authorization request for mode.
	AuthCodeURL(ctx context.Context, state, nonce, codeVerifier string, mode LoginMode) (string, error)
	Exchange(ctx context.Context, code, codeVerifier, nonce string) (Claims, error)
	// VerifyLogoutToken checks an OIDC back-channel logout token and returns
	// the issuer and subject it names; ErrInvalidLogout if it is not valid.
	VerifyLogoutToken(ctx context.Context, rawToken string) (issuer, subject string, err error)
}
