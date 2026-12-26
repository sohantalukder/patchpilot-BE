package storerelease

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// Release statuses a store_releases row can have. Android uses Play's four;
// iOS TestFlight builds are processing, ready or failed; App Store versions
// are draft, submitted, approved, rejected, in_progress (phased, active),
// halted (phased, paused) or completed. superseded means the store replaced it.
const (
	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusFailed     = "failed"
	StatusDraft      = "draft"
	StatusInProgress = "in_progress"
	StatusHalted     = "halted"
	StatusCompleted  = "completed"
	StatusSubmitted  = "submitted"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
	StatusSuperseded = "superseded"
)

// Statuses lists every status, for contracts and validation.
var Statuses = []string{StatusProcessing, StatusReady, StatusFailed, StatusDraft, StatusInProgress, StatusHalted, StatusCompleted,
	StatusSubmitted, StatusApproved, StatusRejected, StatusSuperseded}

// Release is one store_releases row's store facts.
type Release struct {
	Platform, Version, Build, StoreBuildID, Track, Status string
	// RolloutFraction is Play's staged share; 0 means none.
	RolloutFraction float64
	// PhasedState is inactive, active, paused or complete; empty without a phased release.
	PhasedState string
	PhasedDay   *int
	ReviewState string
	Priority    *int64
}

// PlayStatus maps a Play release status to a row status.
func PlayStatus(s play.Status) string {
	switch s {
	case play.StatusInProgress:
		return StatusInProgress
	case play.StatusHalted:
		return StatusHalted
	case play.StatusCompleted:
		return StatusCompleted
	}
	return StatusDraft
}

// AppStoreStatus maps an App Store version's appVersionState and its phased
// release (nil: none) to a row status.
func AppStoreStatus(state string, phased *appstore.PhasedRelease) string {
	switch state {
	case "WAITING_FOR_REVIEW", "IN_REVIEW", "READY_FOR_REVIEW", "WAITING_FOR_EXPORT_COMPLIANCE":
		return StatusSubmitted
	case "PENDING_DEVELOPER_RELEASE", "PENDING_APPLE_RELEASE", "ACCEPTED", "PROCESSING_FOR_DISTRIBUTION", "PROCESSING_FOR_APP_STORE":
		return StatusApproved
	case "REJECTED", "METADATA_REJECTED", "INVALID_BINARY":
		return StatusRejected
	case "REPLACED_WITH_NEW_VERSION", "REMOVED_FROM_SALE", "DEVELOPER_REMOVED_FROM_SALE", "NOT_APPLICABLE":
		return StatusSuperseded
	case "READY_FOR_DISTRIBUTION", "READY_FOR_SALE":
		if phased != nil {
			switch phased.State {
			case appstore.PhasedActive:
				return StatusInProgress
			case appstore.PhasedPaused:
				return StatusHalted
			}
		}
		return StatusCompleted
	}
	return StatusDraft
}

// PhasedName is how a row records an Apple phased release state.
func PhasedName(s appstore.PhasedState) string { return strings.ToLower(string(s)) }

// ActionRelease is the row an executed action leaves. iOS halt, resume and
// complete don't name a build: they change the App Store version's row.
func ActionRelease(a Action) Release {
	if a.Platform == "android" {
		r := Release{Platform: a.Platform, Track: a.Track, Build: AndroidBuild(a.VersionCodes), Version: a.AppVersion, RolloutFraction: a.UserFraction, Priority: a.Priority}
		if r.Version == "" {
			r.Version = r.Build
		}
		r.Status = PlayStatus(a.PlayRelease().Status)
		if r.Status == StatusCompleted {
			r.RolloutFraction = 0
		}
		return r
	}
	r := Release{Platform: a.Platform, Track: TrackAppStore, Version: a.AppVersion, Build: a.Build}
	switch a.Op {
	case OpSubmit:
		r.Status, r.ReviewState = StatusSubmitted, "WAITING_FOR_REVIEW"
		if a.Phased {
			r.PhasedState = PhasedName(appstore.PhasedInactive)
		}
	case OpHalt:
		r.Status, r.PhasedState = StatusHalted, PhasedName(appstore.PhasedPaused)
	case OpResume:
		r.Status, r.PhasedState = StatusInProgress, PhasedName(appstore.PhasedActive)
	case OpComplete:
		r.Status, r.PhasedState = StatusCompleted, PhasedName(appstore.PhasedComplete)
	}
	return r
}

var (
	reviewPattern  = regexp.MustCompile(`^[A-Z_]{1,60}$`)
	buildIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)
)

// Validate checks a reported release against what store_releases accepts.
func (r Release) Validate() error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidRelease, msg) }
	switch {
	case r.Platform != "android" && r.Platform != "ios":
		return bad("platform must be android or ios")
	case !versionPattern.MatchString(r.Version) || !versionPattern.MatchString(r.Build):
		return bad("version and build are 1 to 64 letters, digits, '.', '+' or '-'")
	case r.Platform == "android" && !trackPattern.MatchString(r.Track):
		return bad("name the Play track")
	case r.Platform == "ios" && r.Track != TrackTestFlight && r.Track != TrackAppStore:
		return bad("an iOS track is testflight or app_store")
	case !slices.Contains(Statuses, r.Status):
		return bad("unknown status " + strconv.Quote(r.Status))
	case r.StoreBuildID != "" && !buildIDPattern.MatchString(r.StoreBuildID):
		return bad("storeBuildId is 1 to 100 letters, digits, '.', '_', ':' or '-'")
	case r.RolloutFraction != 0 && (r.RolloutFraction <= 0 || r.RolloutFraction >= 1 || (r.Status != StatusInProgress && r.Status != StatusHalted)):
		return bad("a rollout share is above 0 and below 1, with status in_progress or halted")
	case r.Platform == "android" && (r.PhasedState != "" || r.PhasedDay != nil || r.ReviewState != ""):
		return bad("phased release and review state are for iOS")
	case r.Platform == "ios" && r.Priority != nil:
		return bad("the in-app update priority is for Android")
	case r.PhasedState != "" && !slices.Contains([]string{"inactive", "active", "paused", "complete"}, r.PhasedState):
		return bad("phasedState is inactive, active, paused or complete")
	case r.PhasedDay != nil && (*r.PhasedDay < 0 || *r.PhasedDay > 7):
		return bad("phasedDay is 0 to 7")
	case r.ReviewState != "" && !reviewPattern.MatchString(r.ReviewState):
		return bad("reviewState is Apple's appVersionState, e.g. WAITING_FOR_REVIEW")
	case r.Priority != nil && (*r.Priority < 0 || *r.Priority > 5):
		return bad("the in-app update priority is 0 to 5")
	}
	return nil
}

// ErrInvalidRelease means a reported release breaks the rules; its text says which.
var ErrInvalidRelease = errors.New("invalid store release")

// Supersedes lists the statuses a release with status s replaces on its
// track: a completed release replaces every live one, a staged release the
// other staged ones (the completed one keeps serving everyone else).
func Supersedes(s string) []string {
	switch s {
	case StatusCompleted:
		return []string{StatusCompleted, StatusInProgress, StatusHalted}
	case StatusInProgress, StatusHalted:
		return []string{StatusInProgress, StatusHalted}
	}
	return nil
}
