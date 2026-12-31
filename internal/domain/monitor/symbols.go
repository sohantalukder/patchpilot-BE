package monitor

import (
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// Symbol file kinds (ADR-0036 §19).
const (
	SymbolJS     = "js_source_map"
	SymbolR8     = "r8_mapping"
	SymbolNative = "native_lines"
)

// SymbolUploadTTL is how long a source map upload stays open; after it the upload counts as expired.
const SymbolUploadTTL = time.Hour

// SymbolStagingKey is where the CLI PUTs a symbol file in the staging bucket.
func SymbolStagingKey(org, app, id uuid.UUID) string {
	return "symbols/" + org.String() + "/" + app.String() + "/" + id.String() + ".map"
}

// LookupKey is where the worker keeps a symbol file's parsed lookup in the
// monitoring bucket. Source maps keep their A3 key, by bundle digest alone.
func LookupKey(org, app uuid.UUID, kind, debugID string) string {
	if kind != SymbolJS {
		debugID = kind + "-" + debugID
	}
	return "lookups/" + org.String() + "/" + app.String() + "/" + debugID + ".gob.gz"
}

// SymbolArgs asks the worker to parse an uploaded symbol file (ADR-0036 §19).
type SymbolArgs struct {
	OrgID uuid.UUID `json:"org_id"`
	ID    uuid.UUID `json:"id"`
}

// Kind names the job.
func (SymbolArgs) Kind() string { return "monitor_symbols" }

// InsertOpts puts the job on the monitoring queue.
func (SymbolArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: "monitor"} }
