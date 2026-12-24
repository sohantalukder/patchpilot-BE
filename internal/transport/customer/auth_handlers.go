package customer

import "net/http"

// StartLogin redirects the browser to the customer identity provider.
func (s server) StartLogin(w http.ResponseWriter, r *http.Request, p StartLoginParams) {
	s.web.StartLogin(w, r, p.ReturnTo, p.Reauth != nil && *p.Reauth)
}

// CompleteLogin finishes customer sign-in and sets the session cookie.
func (s server) CompleteLogin(w http.ResponseWriter, r *http.Request, p CompleteLoginParams) {
	s.web.CompleteLogin(w, r, p.Code, p.State, p.Error)
}
