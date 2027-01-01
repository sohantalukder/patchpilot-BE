package monitor

import (
	"net/mail"
	"strings"

	"github.com/google/uuid"
)

// Feedback is what a user wrote in the app (ADR-0057): a message, the name and email they chose to give, and the error
// record it is about.
type Feedback struct {
	common
	Message string     `json:"message"`
	Name    string     `json:"name,omitzero"`
	Email   string     `json:"email,omitzero"`
	Error   *uuid.UUID `json:"error,omitzero"`
}

func (f *Feedback) check() bool {
	if f.Message = redactText(clean(strings.TrimSpace(f.Message), 4000)); f.Message == "" {
		return false
	}
	f.Name = clean(strings.TrimSpace(f.Name), 128)
	if f.Email != "" {
		a, err := mail.ParseAddress(f.Email)
		if err != nil || a.Address != f.Email || len(f.Email) > 254 {
			return false
		}
	}
	return f.Error == nil || f.Error.Version() == 7
}
