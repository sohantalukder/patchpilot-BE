// Package contact is the public contact form for people without an account
// (ADR-0033): a request is stored pending, confirmed from an emailed link,
// then answered by support staff by email. It never logs emails, names or
// message text.
package contact

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// Limits on the form (ADR-0033 §3).
const (
	MaxBody    = 16 << 10
	MaxName    = 100
	MaxEmail   = 254
	MaxMessage = 5000
	MaxReply   = 10000
	// ConfirmTTL is how long a confirmation link works.
	ConfirmTTL = 30 * time.Minute
)

// Rate limits: per client address, and per email address (keyed by its SHA-256).
var (
	IPLimit    = ratelimit.Rule{Name: "contact_ip", Limit: 5, Window: time.Hour}
	EmailLimit = ratelimit.Rule{Name: "contact_email", Limit: 3, Window: 24 * time.Hour}
)

// Topics a request can be about.
var Topics = []string{"sales", "support", "security", "other"}

// ErrInvalid wraps a field error; its text is safe to show.
var ErrInvalid = errors.New("invalid contact form")

// Form is what the public site sends.
type Form struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Topic   string `json:"topic"`
	Message string `json:"message"`
	// Website is the honeypot: people leave it empty.
	Website string `json:"website"`
}

// IsBot is true when the honeypot is filled.
func (f Form) IsBot() bool { return strings.TrimSpace(f.Website) != "" }

// Clean trims the form, lowercases the email and checks every field.
func (f Form) Clean() (Form, error) {
	f.Name, f.Message, f.Topic = strings.TrimSpace(f.Name), strings.TrimSpace(f.Message), strings.TrimSpace(f.Topic)
	email, err := Email(f.Email)
	if err != nil {
		return f, err
	}
	f.Email = email
	switch n := utf8.RuneCountInString(f.Name); {
	case !utf8.ValidString(f.Name) || n < 1 || n > MaxName || strings.ContainsFunc(f.Name, unicode.IsControl):
		return f, fmt.Errorf("%w: name must be 1 to %d characters on one line", ErrInvalid, MaxName)
	}
	if !validTopic(f.Topic) {
		return f, fmt.Errorf("%w: topic must be sales, support, security or other", ErrInvalid)
	}
	if n := utf8.RuneCountInString(f.Message); !utf8.ValidString(f.Message) || n < 1 || n > MaxMessage || strings.ContainsRune(f.Message, 0) {
		return f, fmt.Errorf("%w: message must be 1 to %d characters", ErrInvalid, MaxMessage)
	}
	return f, nil
}

// Email checks a bare address (no display name) and lowercases it.
func Email(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Address != raw || len(raw) > MaxEmail || !strings.Contains(raw[strings.LastIndexByte(raw, '@')+1:], ".") {
		return "", fmt.Errorf("%w: email must be an address like name@example.com", ErrInvalid)
	}
	return strings.ToLower(raw), nil
}

func validTopic(t string) bool {
	for _, x := range Topics {
		if t == x {
			return true
		}
	}
	return false
}

// EmailKey is the per-address rate-limit key: the address's SHA-256.
func EmailKey(email string) string {
	sum := sha256.Sum256([]byte(email))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// NewToken returns a confirmation token for the link and the SHA-256 to store.
func NewToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(b), sum[:]
}

// TokenHash hashes a token from a link; false when it can't be one of ours.
func TokenHash(token string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 32 {
		return nil, false
	}
	sum := sha256.Sum256(b)
	return sum[:], true
}

// ConfirmEmailArgs is the worker job that emails a request's confirmation link.
type ConfirmEmailArgs struct {
	RequestID uuid.UUID `json:"request_id"`
}

// Kind names the job.
func (ConfirmEmailArgs) Kind() string { return "contact_confirm_email" }

// ReplyEmailArgs is the worker job that emails a staff reply. The database
// function staff_contact_reply queues it.
type ReplyEmailArgs struct {
	ReplyID uuid.UUID `json:"reply_id"`
}

// Kind names the job.
func (ReplyEmailArgs) Kind() string { return "contact_reply_email" }
