package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/oauth2"
)

// maxRefreshToken bounds a refresh token PatchPilot will keep.
const maxRefreshToken = 8192

// Refresh trades a refresh token for an access token and the refresh token
// to keep next (the IdP may rotate it). ErrProviderSessionEnded when the IdP
// refuses the grant: its session ended, was revoked, or timed out.
func (p *OIDCProvider) Refresh(ctx context.Context, refreshToken string) (access, refresh string, err error) {
	oc, _, err := p.ready()
	if err != nil {
		return "", "", err
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, p.client)
	tok, err := oc.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
	if re := (*oauth2.RetrieveError)(nil); errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
		return "", "", ErrProviderSessionEnded
	}
	if err != nil {
		return "", "", fmt.Errorf("%w: refresh: %v", ErrProviderUnavailable, err)
	}
	refresh = tok.RefreshToken
	if refresh == "" || len(refresh) > maxRefreshToken {
		refresh = refreshToken
	}
	return tok.AccessToken, refresh, nil
}

// account is the IdP's own-account representation (Keycloak's account API).
type account struct {
	Username   string              `json:"username"`
	Email      string              `json:"email,omitempty"`
	FirstName  string              `json:"firstName"`
	LastName   string              `json:"lastName"`
	Attributes map[string][]string `json:"attributes,omitempty"`
}

// GetProfile reads the person's name and username with their access token.
func (p *OIDCProvider) GetProfile(ctx context.Context, access string) (Profile, error) {
	a, err := p.getAccount(ctx, access)
	if err != nil {
		return Profile{}, err
	}
	return Profile{FirstName: a.FirstName, LastName: a.LastName, Username: a.Username}, nil
}

// UpdateProfile changes the person's name and username, keeping every other
// field the IdP holds (email and attributes are sent back unchanged).
func (p *OIDCProvider) UpdateProfile(ctx context.Context, access string, pr Profile) error {
	a, err := p.getAccount(ctx, access)
	if err != nil {
		return err
	}
	a.FirstName, a.LastName, a.Username = pr.FirstName, pr.LastName, pr.Username
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	res, err := p.accountCall(ctx, http.MethodPost, access, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusConflict {
		return profileRefusal(io.LimitReader(res.Body, 64<<10))
	}
	return accountStatus(res)
}

func (p *OIDCProvider) getAccount(ctx context.Context, access string) (account, error) {
	res, err := p.accountCall(ctx, http.MethodGet, access, nil)
	if err != nil {
		return account{}, err
	}
	defer res.Body.Close()
	if err := accountStatus(res); err != nil {
		return account{}, err
	}
	var a account
	if err := json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&a); err != nil {
		return account{}, fmt.Errorf("%w: account: %v", ErrProviderUnavailable, err)
	}
	return a, nil
}

func (p *OIDCProvider) accountCall(ctx context.Context, method, access string, body []byte) (*http.Response, error) {
	if p.cfg.ProfileAPIURL == "" {
		return nil, ErrActionUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, method, p.cfg.ProfileAPIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: account: %v", ErrProviderUnavailable, err)
	}
	return res, nil
}

func accountStatus(res *http.Response) error {
	switch {
	case res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusUnauthorized:
		return ErrProviderSessionEnded
	default:
		return fmt.Errorf("%w: account: %s", ErrProviderUnavailable, res.Status)
	}
}

// profileMessages turns the IdP's validation codes into words the console can
// show; anything else gets a generic line, never the IdP's raw text.
var profileMessages = map[string]string{
	"usernameExistsMessage":               "That username is taken.",
	"readOnlyUsernameMessage":             "Your username can't be changed here.",
	"missingUsernameMessage":              "Enter a username.",
	"missingFirstNameMessage":             "Enter your first name.",
	"missingLastNameMessage":              "Enter your last name.",
	"error-user-attribute-required":       "Fill in every field.",
	"error-invalid-length":                "One of the fields is too long or too short.",
	"error-username-invalid-character":    "The username can use letters, digits and . _ - @ only.",
	"error-person-name-invalid-character": "Names can't contain those characters.",
	"error-invalid-value":                 "One of the fields isn't valid.",
}

func profileRefusal(body io.Reader) error {
	var e struct {
		ErrorMessage string `json:"errorMessage"`
		Errors       []struct {
			ErrorMessage string `json:"errorMessage"`
		} `json:"errors"`
	}
	_ = json.NewDecoder(body).Decode(&e)
	codes := []string{e.ErrorMessage}
	for _, x := range e.Errors {
		codes = append(codes, x.ErrorMessage)
	}
	for _, c := range codes {
		if m, ok := profileMessages[c]; ok {
			return &ProfileError{Message: m}
		}
	}
	return &ProfileError{Message: "Your sign-in provider didn't accept this change. Check the fields and try again."}
}
