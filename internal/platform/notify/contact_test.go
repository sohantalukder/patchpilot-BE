package notify

import (
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestContactConfirmBodiesEscapeAndCarryTheLink(t *testing.T) {
	link := "https://api.example.com/v1/contact/confirm?token=abc_-123"
	text, html, err := contactConfirmBodies(`<b>Ada</b>`, link, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, link) || !strings.Contains(html, `href="https://api.example.com/v1/contact/confirm?token=abc_-123"`) {
		t.Error("the link is missing")
	}
	if strings.Contains(html, "<b>Ada</b>") || !strings.Contains(html, "&lt;b&gt;Ada&lt;/b&gt;") {
		t.Error("the name is not escaped")
	}
	if !strings.Contains(text, "30 minutes") || !strings.Contains(html, "30 minutes") {
		t.Error("the expiry is missing")
	}
}

func TestContactReplyBodiesEscapeTheReply(t *testing.T) {
	_, html, err := contactReplyBodies("Ada", `<script>x</script> thanks`, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Error("the reply is not escaped")
	}
	if strings.Contains(html, "Reply to this email") {
		t.Error("offers replies without a Reply-To")
	}
}

func TestReplyToHeader(t *testing.T) {
	m := &SMTP{from: mustAddr(t, "PatchPilot <no-reply@example.com>")}
	msg, err := m.build(mustAddr(t, "ada@example.com"), "Support <support@example.com>", "s", "t", "h")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(msg), "\r\nReply-To: Support <support@example.com>\r\n") {
		t.Errorf("no Reply-To header in %q", msg)
	}
}

func mustAddr(t *testing.T, s string) *mail.Address {
	t.Helper()
	a, err := mail.ParseAddress(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
