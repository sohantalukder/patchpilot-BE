package websession

import (
	"net/http"
	"strings"
	"time"
)

// Cookie is a session cookie. Names must use the __Host- prefix: browsers only
// accept it with Secure, Path=/ and no Domain, so it never leaves the app's host.
type Cookie struct {
	Name     string
	SameSite http.SameSite
	plain    bool
}

// PlainHTTP is the same cookie for a dashboard served over plain http in
// local development: no __Host- prefix and no Secure flag, because Safari
// refuses Secure cookies on http://127.0.0.1. It stays HttpOnly, host-only
// and SameSite. Binaries use it only when APP_ENV is development and the
// dashboard origin is http:// (config refuses http origins elsewhere).
func (c Cookie) PlainHTTP() Cookie {
	return Cookie{Name: strings.TrimPrefix(c.Name, "__Host-"), SameSite: c.SameSite, plain: true}
}

// Issue is the Set-Cookie value for a new session token.
func (c Cookie) Issue(token string, maxAge time.Duration) string {
	return c.cookie(token, int(maxAge.Seconds())).String()
}

// Clear is the Set-Cookie value that deletes the cookie.
func (c Cookie) Clear() string {
	return c.cookie("", -1).String()
}

func (c Cookie) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: c.Name, Value: value, Path: "/", MaxAge: maxAge,
		Secure: !c.plain, HttpOnly: true, SameSite: c.SameSite,
	}
}

// Read returns the cookie's value from request headers ("" if absent).
func (c Cookie) Read(h http.Header) string {
	v, err := (&http.Request{Header: h}).Cookie(c.Name)
	if err != nil {
		return ""
	}
	return v.Value
}
