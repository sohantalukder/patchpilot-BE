package config

import (
	"errors"
	"strings"
)

// LoadMonitorKey reads MONITOR_KEY, ingest-api's master key: it keys
// installation tokens, installation and user hashes and rate-limit keys
// (ADR-0036). At least 32 characters; a local value is refused outside development and test.
func LoadMonitorKey(getenv func(string) string, env Env) ([]byte, error) {
	key := getenv("MONITOR_KEY")
	if len(key) < 32 {
		return nil, errors.New("MONITOR_KEY must be at least 32 characters")
	}
	if !env.LocalOnly() && strings.Contains(key, localPasswordMarker) {
		return nil, errors.New("MONITOR_KEY is a local development value")
	}
	return []byte(key), nil
}
