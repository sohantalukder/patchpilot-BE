// Package migrations embeds the Goose SQL migrations so cmd/migrate ships them.
package migrations

import "embed"

// FS holds every migration file.
//
//go:embed *.sql
var FS embed.FS
