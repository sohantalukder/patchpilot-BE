package notify

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// SMTP sends mail to real addresses through a provider's submission server
// (P12: sign-in codes). SMTP_URL picks the transport:
//
//	smtps://user:pass@host:465          implicit TLS
//	smtp+starttls://user:pass@host:587  STARTTLS, required
//	smtp://host:1025                     plain, local development only (Mailpit)
//
// SMTP_PROXY (http://host:port) tunnels the connection with HTTP CONNECT, as
// the deploy unit's egress proxy requires (ADR-0024).
type SMTP struct {
	server   *url.URL
	from     *mail.Address
	proxy    *url.URL
	dialTime time.Duration
}

// LoadSMTP reads SMTP_URL, MAIL_FROM and SMTP_PROXY. It returns nil, nil when
// SMTP_URL is unset. Plain smtp:// is refused unless localOnly.
func LoadSMTP(getenv func(string) string, localOnly bool) (*SMTP, error) {
	raw := getenv("SMTP_URL")
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Port() == "" {
		return nil, errors.New("SMTP_URL must be smtps://, smtp+starttls:// or smtp:// with a host and port")
	}
	switch u.Scheme {
	case "smtps", "smtp+starttls":
	case "smtp":
		if !localOnly {
			return nil, errors.New("SMTP_URL must use TLS (smtps:// or smtp+starttls://) outside development and test")
		}
	default:
		return nil, errors.New("SMTP_URL must be smtps://, smtp+starttls:// or smtp://")
	}
	from, err := mail.ParseAddress(getenv("MAIL_FROM"))
	if err != nil {
		return nil, errors.New(`MAIL_FROM must be an address like "PatchPilot <no-reply@example.com>"`)
	}
	m := &SMTP{server: u, from: from, dialTime: 10 * time.Second}
	if p := getenv("SMTP_PROXY"); p != "" {
		if m.proxy, err = url.Parse(p); err != nil || m.proxy.Scheme != "http" || m.proxy.Host == "" {
			return nil, errors.New("SMTP_PROXY must be http://host:port")
		}
	}
	return m, nil
}

// SendSignInCode emails a sign-in code.
func (m *SMTP) SendSignInCode(ctx context.Context, to, code string, ttl time.Duration) error {
	text, html, err := signInCodeBodies(code, ttl)
	if err != nil {
		return err
	}
	return m.Send(ctx, to, "Your PatchPilot sign-in code: "+code, text, html)
}

// Send delivers one message with a plain text and an HTML part.
func (m *SMTP) Send(ctx context.Context, to, subject, text, html string) error {
	return m.send(ctx, to, "", subject, text, html)
}

// send is Send with an optional Reply-To address, already checked by the caller's config.
func (m *SMTP) send(ctx context.Context, to, replyTo, subject, text, html string) error {
	rcpt, err := mail.ParseAddress(to)
	if err != nil || strings.ContainsAny(to+replyTo, "\r\n") {
		return errors.New("invalid recipient address")
	}
	msg, err := m.build(rcpt, replyTo, subject, text, html)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := m.dial(ctx)
	if err != nil {
		return fmt.Errorf("smtp connect: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	host := m.server.Hostname()
	if m.server.Scheme == "smtps" {
		conn = tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp hello: %w", err)
	}
	defer c.Close()
	if m.server.Scheme == "smtp+starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("smtp server does not offer STARTTLS")
		}
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if user := m.server.User; user != nil {
		pass, _ := user.Password()
		if err := c.Auth(smtp.PlainAuth("", user.Username(), pass, host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(rcpt.Address); err != nil {
		return fmt.Errorf("smtp rcpt: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp send: %w", err)
	}
	return c.Quit()
}

func (m *SMTP) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: m.dialTime}
	if m.proxy == nil {
		return d.DialContext(ctx, "tcp", m.server.Host)
	}
	conn, err := d.DialContext(ctx, "tcp", m.proxy.Host)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", m.server.Host, m.server.Host)
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("proxy refused the tunnel: %s", res.Status)
	}
	return conn, nil
}

func (m *SMTP) build(to *mail.Address, replyTo, subject, text, html string) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, part := range []struct{ kind, content string }{{"text/plain", text}, {"text/html", html}} {
		w, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind + "; charset=utf-8"}, "Content-Transfer-Encoding": {"8bit"}})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(part.content)); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	var msg bytes.Buffer
	for _, h := range [][2]string{
		{"From", m.from.String()},
		{"To", to.String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + hex.EncodeToString(id) + "@" + domainOf(m.from.Address) + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "multipart/alternative; boundary=" + mw.Boundary()},
	} {
		msg.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	if replyTo != "" {
		msg.WriteString("Reply-To: " + replyTo + "\r\n")
	}
	msg.WriteString("\r\n")
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}

func domainOf(addr string) string {
	if i := strings.LastIndexByte(addr, '@'); i >= 0 {
		return addr[i+1:]
	}
	return "localhost"
}
