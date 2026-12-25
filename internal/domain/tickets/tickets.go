// Package tickets holds the rules for support tickets (ADR-0023): statuses,
// text limits, the attachment types and limits, object keys, the worker job
// and the attachment content check. It has no database or storage code.
package tickets

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// Limits.
const (
	MaxSubject             = 200
	MinSubject             = 3
	MaxBody                = 10000
	MaxAttachmentBytes     = 10 << 20
	MaxAttachmentsPerReply = 5
	// UploadTTL is how long an attachment upload URL stays valid.
	UploadTTL = 15 * time.Minute
	// CheckDelay is when, after UploadTTL, the worker checks an upload nobody completed.
	CheckDelay = time.Minute
	// LinkTTL is how long a download link works.
	LinkTTL = 5 * time.Minute
)

// Statuses a ticket can have.
const (
	Open              = "open"
	WaitingOnCustomer = "waiting_on_customer"
	WaitingOnSupport  = "waiting_on_support"
	Resolved          = "resolved"
)

// ValidStatus reports whether s is a ticket status.
func ValidStatus(s string) bool {
	return s == Open || s == WaitingOnCustomer || s == WaitingOnSupport || s == Resolved
}

// extensions maps each allowed content type to its file name extensions.
var extensions = map[string][]string{
	"image/png":        {".png"},
	"image/jpeg":       {".jpg", ".jpeg"},
	"image/webp":       {".webp"},
	"application/pdf":  {".pdf"},
	"text/plain":       {".txt", ".log"},
	"application/json": {".json"},
	"application/zip":  {".zip"},
}

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Subject trims and checks a subject. Its error text is safe to show.
func Subject(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := len([]rune(s)); n < MinSubject || n > MaxSubject {
		return "", fmt.Errorf("the subject must be %d to %d characters", MinSubject, MaxSubject)
	}
	return s, nil
}

// Body trims and checks a message. Its error text is safe to show.
func Body(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := len([]rune(s)); n < 1 || n > MaxBody {
		return "", fmt.Errorf("the message must be 1 to %d characters", MaxBody)
	}
	return s, nil
}

// Attachment checks a declared file. Its error text is safe to show.
func Attachment(fileName, contentType, sha256 string, size int64) error {
	exts, ok := extensions[contentType]
	switch {
	case !ok:
		return errors.New("attach PNG, JPEG, WebP, PDF, text, log, JSON or ZIP files")
	case len([]rune(fileName)) < 1 || len([]rune(fileName)) > 200 || strings.ContainsAny(fileName, `/\`) ||
		strings.IndexFunc(fileName, unicode.IsControl) >= 0 || strings.HasPrefix(fileName, "."):
		return errors.New("the file name must be 1 to 200 characters with no slashes or control characters")
	case !hasExt(fileName, exts):
		return fmt.Errorf("a %s file name must end in %s", contentType, strings.Join(exts, " or "))
	case !digestPattern.MatchString(sha256):
		return errors.New("sha256 must be 64 lowercase hex characters")
	case size < 1 || size > MaxAttachmentBytes:
		return fmt.Errorf("a file must be 1 to %d bytes (10 MiB)", MaxAttachmentBytes)
	}
	return nil
}

func hasExt(name string, exts []string) bool {
	ext := strings.ToLower(path.Ext(name))
	for _, e := range exts {
		if ext == e {
			return true
		}
	}
	return false
}

// StagingKey is where the customer uploads an attachment's bytes.
func StagingKey(orgID, attachmentID uuid.UUID) string {
	return "ticket-uploads/" + orgID.String() + "/" + attachmentID.String()
}

// VerifiedKey is where the worker stores a checked attachment. customer-api
// and admin-api may read only under "tickets/".
func VerifiedKey(orgID, attachmentID uuid.UUID) string {
	return "tickets/" + orgID.String() + "/" + attachmentID.String()
}

// CheckArgs is the job that checks an uploaded attachment.
type CheckArgs struct {
	OrgID        uuid.UUID `json:"org_id"`
	AttachmentID uuid.UUID `json:"attachment_id"`
}

// Kind names the job for River.
func (CheckArgs) Kind() string { return "ticket_attachment_check" }
