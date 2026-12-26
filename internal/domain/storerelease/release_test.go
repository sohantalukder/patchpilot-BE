package storerelease

import (
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

func TestAppStoreStatus(t *testing.T) {
	active := &appstore.PhasedRelease{State: appstore.PhasedActive}
	paused := &appstore.PhasedRelease{State: appstore.PhasedPaused}
	cases := []struct {
		state  string
		phased *appstore.PhasedRelease
		want   string
	}{
		{"PREPARE_FOR_SUBMISSION", nil, StatusDraft},
		{"WAITING_FOR_REVIEW", nil, StatusSubmitted},
		{"IN_REVIEW", nil, StatusSubmitted},
		{"PENDING_DEVELOPER_RELEASE", nil, StatusApproved},
		{"REJECTED", nil, StatusRejected},
		{"READY_FOR_DISTRIBUTION", nil, StatusCompleted},
		{"READY_FOR_DISTRIBUTION", active, StatusInProgress},
		{"READY_FOR_DISTRIBUTION", paused, StatusHalted},
		{"REPLACED_WITH_NEW_VERSION", nil, StatusSuperseded},
		{"SOMETHING_NEW", nil, StatusDraft},
	}
	for _, c := range cases {
		if got := AppStoreStatus(c.state, c.phased); got != c.want {
			t.Errorf("%s: %s, want %s", c.state, got, c.want)
		}
	}
}

func TestActionRelease(t *testing.T) {
	r := ActionRelease(android(OpComplete, "production", 0, 46, 45))
	if r.Track != "production" || r.Build != "45+46" || r.Version != "45+46" || r.Status != StatusCompleted || r.RolloutFraction != 0 {
		t.Fatalf("android = %+v", r)
	}
	a := ios(OpSubmit, "1.2.0", "45")
	a.Phased = true
	r = ActionRelease(a)
	if r.Track != TrackAppStore || r.Status != StatusSubmitted || r.PhasedState != "inactive" || r.ReviewState != "WAITING_FOR_REVIEW" {
		t.Fatalf("ios = %+v", r)
	}
	if r := ActionRelease(ios(OpHalt, "1.2.0", "")); r.Status != StatusHalted || r.PhasedState != "paused" || r.Build != "" {
		t.Fatalf("ios halt = %+v", r)
	}
}

func TestReportedReleaseRules(t *testing.T) {
	day, eight, prio := 3, 8, int64(2)
	good := []Release{
		{Platform: "android", Version: "1.2.0", Build: "45", Track: "production", Status: StatusInProgress, RolloutFraction: 0.1, Priority: &prio},
		{Platform: "ios", Version: "1.2.0", Build: "45", Track: TrackTestFlight, Status: StatusProcessing, StoreBuildID: "b-1"},
		{Platform: "ios", Version: "1.2.0", Build: "45", Track: TrackAppStore, Status: StatusInProgress, PhasedState: "active", PhasedDay: &day, ReviewState: "READY_FOR_DISTRIBUTION"},
	}
	for _, r := range good {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	base := good[0]
	bad := map[string]func(r *Release){
		"web":                  func(r *Release) { r.Platform = "web" },
		"empty version":        func(r *Release) { r.Version = "" },
		"unknown status":       func(r *Release) { r.Status = "live" },
		"share when completed": func(r *Release) { r.Status = StatusCompleted },
		"share of one":         func(r *Release) { r.RolloutFraction = 1 },
		"phased on android":    func(r *Release) { r.PhasedState = "active" },
		"ios track on play":    func(r *Release) { r.Track = "" },
		"priority on ios": func(r *Release) {
			r.Platform, r.Track, r.RolloutFraction, r.Status = "ios", TrackAppStore, 0, StatusDraft
		},
		"ios custom track": func(r *Release) { r.Platform, r.Priority, r.Track = "ios", nil, "beta" },
		"day eight":        func(r *Release) { r.Platform, r.Priority, r.Track, r.PhasedDay = "ios", nil, TrackAppStore, &eight },
		"lowercase review": func(r *Release) {
			r.Platform, r.Priority, r.Track, r.ReviewState = "ios", nil, TrackAppStore, "in_review"
		},
		"build id with slash": func(r *Release) { r.StoreBuildID = "a/b" },
	}
	for name, change := range bad {
		r := base
		change(&r)
		if err := r.Validate(); !errors.Is(err, ErrInvalidRelease) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(Supersedes(StatusCompleted)) != 3 || len(Supersedes(StatusHalted)) != 2 || Supersedes(StatusDraft) != nil {
		t.Fatal("supersedes")
	}
}
