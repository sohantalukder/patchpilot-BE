package storerelease

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// ErrInvalidAction means an action breaks the store's rules; its text says which.
var ErrInvalidAction = errors.New("invalid store action")

// Ops a store action can take. Android: promote puts version codes on a
// track; rollout and resume set the staged share; halt stops it; complete
// releases to everyone. iOS: submit sends a version for review (optionally
// with a phased release); halt, resume and complete move the phased release.
const (
	OpPromote  = "promote"
	OpRollout  = "rollout"
	OpHalt     = "halt"
	OpResume   = "resume"
	OpComplete = "complete"
	OpSubmit   = "submit"
)

var (
	trackPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._:-]{0,99}$`)
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
)

// Action is what an approval binds: one store change for one app platform.
// Its canonical JSON (Canonical) is hashed into the approval digest, so it
// carries who asked and when.
type Action struct {
	Version      int     `json:"version"`
	OrgID        string  `json:"orgId"`
	AppID        string  `json:"appId"`
	Platform     string  `json:"platform"`
	Op           string  `json:"op"`
	Track        string  `json:"track,omitempty"`
	VersionCodes []int64 `json:"versionCodes,omitempty"`
	UserFraction float64 `json:"userFraction,omitempty"`
	Priority     *int64  `json:"inAppUpdatePriority,omitempty"`
	AppVersion   string  `json:"appVersion,omitempty"`
	Build        string  `json:"build,omitempty"`
	Phased       bool    `json:"phased,omitempty"`
	RequestedBy  string  `json:"requestedBy"`
	RequestedAt  string  `json:"requestedAt"`
}

// Validate checks the action against the store's rules before anything is stored or approved.
func (a Action) Validate() error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", ErrInvalidAction, msg) }
	if a.AppVersion != "" && !versionPattern.MatchString(a.AppVersion) {
		return bad("appVersion must be 1 to 64 letters, digits, '.', '+' or '-'")
	}
	switch a.Platform {
	case "android":
		if !slices.Contains([]string{OpPromote, OpRollout, OpHalt, OpResume, OpComplete}, a.Op) {
			return bad("an Android action is promote, rollout, halt, resume or complete")
		}
		if !trackPattern.MatchString(a.Track) {
			return bad("name the Play track (e.g. production, beta, internal)")
		}
		if len(a.VersionCodes) == 0 || len(a.VersionCodes) > 20 || slices.ContainsFunc(a.VersionCodes, func(c int64) bool { return c < 1 || c > 2100000000 }) {
			return bad("give 1 to 20 version codes between 1 and 2100000000")
		}
		if a.Build != "" || a.Phased {
			return bad("build and phased are for iOS; Android names its version codes")
		}
		staged := a.Op == OpRollout || a.Op == OpHalt || a.Op == OpResume || (a.Op == OpPromote && a.UserFraction != 0)
		if staged && (a.UserFraction <= 0 || a.UserFraction >= 1) {
			return bad("the rollout share must be above 0 and below 1")
		}
		if !staged && a.UserFraction != 0 {
			return bad("complete releases to everyone, without a rollout share")
		}
		if a.Priority != nil && (*a.Priority < 0 || *a.Priority > 5 || a.Op != OpPromote) {
			return bad("the in-app update priority is 0 to 5 and is set only when promoting")
		}
	case "ios":
		if !slices.Contains([]string{OpSubmit, OpHalt, OpResume, OpComplete}, a.Op) {
			return bad("an iOS action is submit, halt, resume or complete (the phased release)")
		}
		if !versionPattern.MatchString(a.AppVersion) {
			return bad("name the App Store version (appVersion, e.g. 1.2.0)")
		}
		if a.Op == OpSubmit && !versionPattern.MatchString(a.Build) {
			return bad("name the build number to submit")
		}
		if a.Op != OpSubmit && (a.Build != "" || a.Phased) {
			return bad("build and phased are only for submit")
		}
		if a.Track != "" || len(a.VersionCodes) > 0 || a.UserFraction != 0 || a.Priority != nil {
			return bad("track, version codes, rollout share and priority are for Android")
		}
	default:
		return bad("platform must be android or ios")
	}
	return nil
}

// Production reports whether the action changes what production users get:
// any change on Play's production track, and every iOS action (review
// submission and the phased release).
func (a Action) Production() bool {
	return a.Platform == "ios" || a.Track == ProductionTrack
}

// Canonical is the action's JSON as stored and hashed, and its SHA-256 in hex.
func (a Action) Canonical() ([]byte, string, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}

// ParseAction reads a stored canonical action.
func ParseAction(b []byte) (Action, error) {
	var a Action
	if err := json.Unmarshal(b, &a); err != nil {
		return Action{}, fmt.Errorf("stored store action: %w", err)
	}
	return a, a.Validate()
}

// AuditAction is the store_release audit action the op records; resume is a rollout.
func AuditAction(op string) string {
	switch op {
	case OpResume, OpRollout:
		return "store_release.rollout"
	case OpUpload:
		return "store_release.upload"
	}
	return "store_release." + op
}

// OpUpload is a CLI report of a new build; it is never an Action.
const OpUpload = "upload"

// AndroidBuild is how a release row names its version codes: sorted, joined with '+'.
func AndroidBuild(codes []int64) string {
	c := slices.Clone(codes)
	slices.Sort(c)
	parts := make([]string, len(c))
	for i, v := range c {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, "+")
}

// PlayRelease is the Play release an Android action writes.
func (a Action) PlayRelease() play.Release {
	r := play.Release{VersionCodes: a.VersionCodes, UserFraction: a.UserFraction, Priority: a.Priority, Status: play.StatusCompleted}
	switch {
	case a.Op == OpHalt:
		r.Status = play.StatusHalted
	case a.UserFraction != 0:
		r.Status = play.StatusInProgress
	}
	return r
}

// PhasedState is the phased release state an iOS halt, resume or complete sets.
func (a Action) PhasedState() appstore.PhasedState {
	switch a.Op {
	case OpHalt:
		return appstore.PhasedPaused
	case OpComplete:
		return appstore.PhasedComplete
	}
	return appstore.PhasedActive
}
