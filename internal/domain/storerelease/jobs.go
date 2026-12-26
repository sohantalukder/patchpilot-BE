package storerelease

import (
	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// Queue runs the store jobs, so slow store calls never hold the default
// queue's workers (artifact checks, rollups).
const Queue = "store"

func storeQueue() river.InsertOpts { return river.InsertOpts{Queue: Queue} }

// VerifyArgs checks a stored key with a read-only store call.
type VerifyArgs struct {
	OrgID        uuid.UUID `json:"org_id"`
	ConnectionID uuid.UUID `json:"connection_id"`
}

// InsertOpts puts the job on the store queue.
func (VerifyArgs) InsertOpts() river.InsertOpts { return storeQueue() }

// Kind names the job for River.
func (VerifyArgs) Kind() string { return "store_verify_connection" }

// SyncArgs reads an app platform's releases from its store into store_releases.
type SyncArgs struct {
	OrgID        uuid.UUID `json:"org_id"`
	ConnectionID uuid.UUID `json:"connection_id"`
}

// InsertOpts puts the job on the store queue.
func (SyncArgs) InsertOpts() river.InsertOpts { return storeQueue() }

// Kind names the job for River.
func (SyncArgs) Kind() string { return "store_sync" }

// ExecuteArgs runs an approved or permitted store action with the stored key.
type ExecuteArgs struct {
	OrgID    uuid.UUID `json:"org_id"`
	ActionID uuid.UUID `json:"action_id"`
}

// InsertOpts puts the job on the store queue.
func (ExecuteArgs) InsertOpts() river.InsertOpts { return storeQueue() }

// Kind names the job for River.
func (ExecuteArgs) Kind() string { return "store_execute" }
