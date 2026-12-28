package config

import (
	"errors"
	"net/mail"
	"strings"
)

// Contact configures the public contact form (ADR-0033). Off (Enabled false)
// unless both PUBLIC_SITE_ORIGIN and CONTACT_IP_HASH_KEY are set.
type Contact struct {
	Enabled bool
	// SiteOrigin is the public site, scheme and host only.
	SiteOrigin string
	// IPHashKey keys the HMAC of client addresses.
	IPHashKey []byte
}

// LoadContact reads PUBLIC_SITE_ORIGIN (https outside development and test)
// and CONTACT_IP_HASH_KEY (at least 32 characters). Setting only one is an error.
func LoadContact(getenv func(string) string, env Env) (Contact, error) {
	origin, key := getenv("PUBLIC_SITE_ORIGIN"), getenv("CONTACT_IP_HASH_KEY")
	if origin == "" && key == "" {
		return Contact{}, nil
	}
	u, err := absoluteURL("PUBLIC_SITE_ORIGIN", origin, env)
	errs := []error{err}
	if err == nil && (u.Path != "" || u.RawQuery != "" || u.Fragment != "") {
		errs = append(errs, errors.New("PUBLIC_SITE_ORIGIN must be an origin like https://www.example.com, without a path"))
	}
	if len(key) < 32 {
		errs = append(errs, errors.New("CONTACT_IP_HASH_KEY must be at least 32 characters"))
	}
	if !env.LocalOnly() && strings.Contains(key, localPasswordMarker) {
		errs = append(errs, errors.New("CONTACT_IP_HASH_KEY is a local development value"))
	}
	if err := errors.Join(errs...); err != nil {
		return Contact{}, err
	}
	return Contact{Enabled: true, SiteOrigin: origin, IPHashKey: []byte(key)}, nil
}

// ContactMail configures the worker's contact emails (ADR-0033). ConfirmURL
// is customer-api's public /v1/contact/confirm; empty turns them off.
type ContactMail struct {
	ConfirmURL string
	// ReplyTo is where answers to staff replies go; empty uses MAIL_FROM.
	ReplyTo string
}

// LoadContactMail reads CONTACT_CONFIRM_URL and CONTACT_REPLY_TO.
func LoadContactMail(getenv func(string) string, env Env) (ContactMail, error) {
	c := ContactMail{ReplyTo: getenv("CONTACT_REPLY_TO")}
	if raw := getenv("CONTACT_CONFIRM_URL"); raw != "" {
		u, err := absoluteURL("CONTACT_CONFIRM_URL", raw, env)
		if err != nil {
			return ContactMail{}, err
		}
		c.ConfirmURL = u.String()
	}
	if c.ReplyTo != "" {
		a, err := mail.ParseAddress(c.ReplyTo)
		if err != nil || strings.ContainsAny(c.ReplyTo, "\r\n") {
			return ContactMail{}, errors.New("CONTACT_REPLY_TO must be an address like support@example.com")
		}
		c.ReplyTo = a.String()
	}
	return c, nil
}
