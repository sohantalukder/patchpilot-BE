package customer

import (
	"net/http"
	"time"
)

// sessionCookieName uses the __Host- prefix: browsers only accept it with
// Secure, Path=/ and no Domain, so it never leaves the app's own host.
const sessionCookieName = "__Host-pp_session"

// sessionCookie is the Set-Cookie value for a new session; maxAge 0 clears it.
func sessionCookie(token string, maxAge time.Duration) string {
	c := &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(maxAge.Seconds()),
	}
	if maxAge <= 0 {
		c.Value, c.MaxAge = "", -1
	}
	return c.String()
}

// sessionToken reads the session cookie from request headers ("" if absent).
func sessionToken(h http.Header) string {
	c, err := (&http.Request{Header: h}).Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}
