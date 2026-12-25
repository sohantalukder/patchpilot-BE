// Package opslog keeps PatchPilot's own request logs, app logs and crashes in
// Postgres for debugging (ADR-0022): redacted, written in the background,
// never slowing or failing a request.
package opslog

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Request is one HTTP request and its response.
type Request struct {
	At                          time.Time
	RequestID, Method, Path     string
	Query, UserAgent            string
	Status                      int
	Duration                    time.Duration
	ActorType                   string
	ActorID, OrgID              uuid.UUID
	Headers                     map[string]string
	RequestBody, ResponseBody   string
	RequestBytes, ResponseBytes int64
	Truncated                   bool
}

// Log is one slog record.
type Log struct {
	At             time.Time
	Level, Message string
	Attrs          map[string]any
	RequestID      string
}

// Crash is a panic or an error report from a web app.
type Crash struct {
	At                        time.Time
	Source                    string // server, worker, browser or next-server
	Service                   string // empty means the sink's own service
	Message, Stack            string
	RequestID, URL, UserAgent string
	Release                   string
}

// Crash sources.
const (
	SourceServer     = "server"
	SourceWorker     = "worker"
	SourceBrowser    = "browser"
	SourceNextServer = "next-server"
)

// Fingerprint groups crashes: the message without digits plus the first
// three stack lines, hashed to 16 hex characters.
func Fingerprint(message, stack string) string {
	msg := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '#'
		}
		return r
	}, message)
	lines := strings.Split(strings.TrimSpace(stack), "\n")
	if len(lines) > 3 {
		lines = lines[:3]
	}
	sum := sha256.Sum256([]byte(msg + "\n" + strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:8])
}
