package config

import "testing"

func TestLoadContact(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	key := "contact-ip-hash-key-0123456789abcdef"
	if c, err := LoadContact(env(nil), Production); err != nil || c.Enabled {
		t.Fatalf("unset: %+v, %v; want off", c, err)
	}
	c, err := LoadContact(env(map[string]string{"PUBLIC_SITE_ORIGIN": "https://www.example.com", "CONTACT_IP_HASH_KEY": key}), Production)
	if err != nil || !c.Enabled || c.SiteOrigin != "https://www.example.com" {
		t.Fatalf("set: %+v, %v", c, err)
	}
	for name, m := range map[string]map[string]string{
		"origin only": {"PUBLIC_SITE_ORIGIN": "https://www.example.com"},
		"key only":    {"CONTACT_IP_HASH_KEY": key},
		"short key":   {"PUBLIC_SITE_ORIGIN": "https://www.example.com", "CONTACT_IP_HASH_KEY": "short"},
		"http":        {"PUBLIC_SITE_ORIGIN": "http://www.example.com", "CONTACT_IP_HASH_KEY": key},
		"path":        {"PUBLIC_SITE_ORIGIN": "https://www.example.com/x", "CONTACT_IP_HASH_KEY": key},
		"local key":   {"PUBLIC_SITE_ORIGIN": "https://www.example.com", "CONTACT_IP_HASH_KEY": "contact-ip-hash-key-local-dev-only-01"},
	} {
		if _, err := LoadContact(env(m), Production); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadContactMail(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := LoadContactMail(env(map[string]string{"CONTACT_CONFIRM_URL": "https://api.example.com/v1/contact/confirm", "CONTACT_REPLY_TO": "support@example.com"}), Production)
	if err != nil || c.ConfirmURL == "" || c.ReplyTo != "<support@example.com>" {
		t.Fatalf("%+v, %v", c, err)
	}
	if _, err := LoadContactMail(env(map[string]string{"CONTACT_REPLY_TO": "a@b.c\r\nBcc: x@y.z"}), Production); err == nil {
		t.Error("header injection in CONTACT_REPLY_TO accepted")
	}
	if _, err := LoadContactMail(env(map[string]string{"CONTACT_CONFIRM_URL": "http://api.example.com/v1/contact/confirm"}), Production); err == nil {
		t.Error("http confirm URL accepted in production")
	}
}
