// Package artifacts holds the rules for uploaded update files (ADR-0013):
// allowed kinds and their limits, quotas, object keys, job arguments and the
// content check the worker runs. It has no database or storage code.
package artifacts

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

// Kind is what a file is declared to be. Only these kinds are accepted.
type Kind string

const (
	HermesBundle Kind = "hermes_bundle"
	Asset        Kind = "asset"
	// DataResource is a file of a data revision (ADR-0028 §4); it also has a declared content type.
	DataResource Kind = "data_resource"
)

// Limits and quotas. shortcut: fixed values until plans and entitlements exist (P8).
const (
	MaxBundleBytes int64 = 64 << 20
	MaxAssetBytes  int64 = 16 << 20
	MaxDataBytes   int64 = 10 << 20
	QuotaBytes     int64 = 5 << 30
	MaxAwaiting          = 200
	// UploadTTL is how long an upload URL and its intent stay valid.
	UploadTTL = 15 * time.Minute
	// ExpiryDelay is when, after UploadTTL, the expiry job looks at an intent.
	ExpiryDelay = time.Minute
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Validate checks a declared kind, lowercase hex SHA-256 and size. Its error text is safe to show.
func Validate(kind Kind, sha256 string, size int64) error {
	limit, ok := MaxBytes(kind)
	if !ok {
		return fmt.Errorf("kind must be %s, %s or %s", HermesBundle, Asset, DataResource)
	}
	if !digestPattern.MatchString(sha256) {
		return errors.New("sha256 must be 64 lowercase hex characters")
	}
	if size < 1 || size > limit {
		return fmt.Errorf("a %s must be 1 to %d bytes", kind, limit)
	}
	return nil
}

// MaxBytes is the size limit of kind; ok is false for unknown kinds.
func MaxBytes(kind Kind) (int64, bool) {
	switch kind {
	case HermesBundle:
		return MaxBundleBytes, true
	case Asset:
		return MaxAssetBytes, true
	case DataResource:
		return MaxDataBytes, true
	}
	return 0, false
}

// StagingKey is where the client uploads an artifact's bytes.
func StagingKey(orgID, artifactID uuid.UUID) string {
	return "uploads/" + orgID.String() + "/" + artifactID.String()
}

// VerifiedKey is the immutable, content-addressed location of verified bytes.
// Dedup is per organization only (ADR-0006).
func VerifiedKey(orgID uuid.UUID, sha256 string) string {
	return "org/" + orgID.String() + "/sha256/" + sha256
}

// VerifyArgs is the job that checks an uploaded artifact.
type VerifyArgs struct {
	OrgID      uuid.UUID `json:"org_id"`
	ArtifactID uuid.UUID `json:"artifact_id"`
}

// Kind names the job for River.
func (VerifyArgs) Kind() string { return "artifact_verify" }

// ExpireArgs is the job that closes an upload intent that was never completed.
type ExpireArgs struct {
	OrgID      uuid.UUID `json:"org_id"`
	ArtifactID uuid.UUID `json:"artifact_id"`
}

// Kind names the job for River.
func (ExpireArgs) Kind() string { return "artifact_expire" }
