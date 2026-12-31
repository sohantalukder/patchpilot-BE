package monitor

import (
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// SymbolUploadTTL is how long a source map upload stays open; after it the upload counts as expired.
const SymbolUploadTTL = time.Hour

// SymbolStagingKey is where the CLI PUTs a source map in the staging bucket.
func SymbolStagingKey(org, app, id uuid.UUID) string {
	return "symbols/" + org.String() + "/" + app.String() + "/" + id.String() + ".map"
}

// LookupKey is where the worker keeps a bundle's parsed lookup in the monitoring bucket.
func LookupKey(org, app uuid.UUID, bundleSHA256 string) string {
	return "lookups/" + org.String() + "/" + app.String() + "/" + bundleSHA256 + ".gob.gz"
}

// SymbolArgs asks the worker to parse an uploaded source map (ADR-0036 §19).
type SymbolArgs struct {
	OrgID uuid.UUID `json:"org_id"`
	ID    uuid.UUID `json:"id"`
}

// Kind names the job.
func (SymbolArgs) Kind() string { return "monitor_symbols" }

// InsertOpts puts the job on the monitoring queue.
func (SymbolArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: "monitor"} }
