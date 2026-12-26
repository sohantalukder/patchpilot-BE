package notify

import (
	"strings"
	"testing"
)

func TestLoadSMTP(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if m, err := LoadSMTP(env(nil), false); m != nil || err != nil {
		t.Fatalf("unset: %v %v", m, err)
	}
	ok := map[string]string{"SMTP_URL": "smtps://u:p@smtp.example.com:465", "MAIL_FROM": "PatchPilot <no-reply@example.com>", "SMTP_PROXY": "http://egress:3128"}
	if m, err := LoadSMTP(env(ok), false); err != nil || m.proxy.Host != "egress:3128" {
		t.Fatalf("valid: %v %v", m, err)
	}
	for name, c := range map[string]map[string]string{
		"plain outside dev": {"SMTP_URL": "smtp://mail:25", "MAIL_FROM": "a@b.c"},
		"no port":           {"SMTP_URL": "smtps://smtp.example.com", "MAIL_FROM": "a@b.c"},
		"bad scheme":        {"SMTP_URL": "http://smtp.example.com:465", "MAIL_FROM": "a@b.c"},
		"bad from":          {"SMTP_URL": "smtps://smtp.example.com:465", "MAIL_FROM": "nope"},
		"bad proxy":         {"SMTP_URL": "smtps://smtp.example.com:465", "MAIL_FROM": "a@b.c", "SMTP_PROXY": "socks5://x:1"},
	} {
		if _, err := LoadSMTP(env(c), false); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := LoadSMTP(env(map[string]string{"SMTP_URL": "smtp://127.0.0.1:1025", "MAIL_FROM": "a@b.c"}), true); err != nil {
		t.Errorf("plain in development: %v", err)
	}
}

func TestSendRefusesHeaderInjection(t *testing.T) {
	m, _ := LoadSMTP(func(k string) string {
		return map[string]string{"SMTP_URL": "smtp://127.0.0.1:1", "MAIL_FROM": "a@b.c"}[k]
	}, true)
	err := m.Send(t.Context(), "victim@example.com\r\nBcc: all@example.com", "s", "t", "h")
	if err == nil || !strings.Contains(err.Error(), "invalid recipient") {
		t.Fatalf("err = %v", err)
	}
}

func TestSignInCodeBodiesEscapeAndCarryTheCode(t *testing.T) {
	text, html, err := signInCodeBodies("123456", 600e9)
	if err != nil || !strings.Contains(text, "123456") || !strings.Contains(html, ">123456<") || !strings.Contains(html, "10 minutes") {
		t.Fatalf("bodies: %v", err)
	}
}

func TestAlertBodiesEscapeEveryField(t *testing.T) {
	a := Alert{Org: "Acme <b>", Subject: "s", Heading: "Deployment paused", Summary: "x", Details: [][2]string{{"App", "<script>"}},
		Link: "https://app.example.com/orgs/1", LinkLabel: "View deployment", Manage: "https://app.example.com/orgs/1/settings/notifications"}
	text, html, err := alertBodies(a)
	if err != nil || strings.Contains(html, "<script>") || strings.Contains(html, "Acme <b>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("html not escaped: %v", err)
	}
	if !strings.Contains(text, "App: <script>") || !strings.Contains(text, a.Manage) || !strings.Contains(html, `href="https://app.example.com/orgs/1"`) {
		t.Fatalf("text = %q", text)
	}
}
