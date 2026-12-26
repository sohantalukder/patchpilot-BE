package storerelease

import (
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

func android(op, track string, fraction float64, codes ...int64) Action {
	return Action{Version: 1, OrgID: "o", AppID: "a", Platform: "android", Op: op, Track: track, VersionCodes: codes, UserFraction: fraction}
}

func ios(op, version, build string) Action {
	return Action{Version: 1, OrgID: "o", AppID: "a", Platform: "ios", Op: op, AppVersion: version, Build: build}
}

func TestActionRules(t *testing.T) {
	five, six := int64(5), int64(6)
	good := []Action{
		android(OpPromote, "production", 0.1, 45), android(OpPromote, "beta", 0, 45, 46), android(OpRollout, "production", 0.5, 45),
		android(OpHalt, "production", 0.5, 45), android(OpResume, "production", 0.5, 45), android(OpComplete, "production", 0, 45),
		ios(OpSubmit, "1.2.0", "45"), ios(OpHalt, "1.2.0", ""), ios(OpResume, "1.2.0", ""), ios(OpComplete, "1.2.0", ""),
	}
	withPriority := android(OpPromote, "production", 0.1, 45)
	withPriority.Priority = &five
	good = append(good, withPriority)
	for _, a := range good {
		if err := a.Validate(); err != nil {
			t.Errorf("%+v: %v", a, err)
		}
	}
	badPriority := android(OpPromote, "production", 0.1, 45)
	badPriority.Priority = &six
	priorityOnRollout := android(OpRollout, "production", 0.1, 45)
	priorityOnRollout.Priority = &five
	phasedHalt := ios(OpHalt, "1.2.0", "")
	phasedHalt.Phased = true
	iosTrack := ios(OpSubmit, "1.2.0", "45")
	iosTrack.Track = "production"
	bad := map[string]Action{
		"unknown platform":      {Platform: "web", Op: OpPromote},
		"submit on android":     android(OpSubmit, "production", 0, 45),
		"no track":              android(OpPromote, "", 0, 45),
		"no version codes":      android(OpPromote, "production", 0),
		"zero version code":     android(OpPromote, "production", 0, 0),
		"rollout without share": android(OpRollout, "production", 0, 45),
		"share of one":          android(OpRollout, "production", 1, 45),
		"complete with a share": android(OpComplete, "production", 0.5, 45),
		"priority above five":   badPriority,
		"priority on rollout":   priorityOnRollout,
		"promote on ios":        ios(OpPromote, "1.2.0", "45"),
		"submit without build":  ios(OpSubmit, "1.2.0", ""),
		"halt without version":  ios(OpHalt, "", ""),
		"phased outside submit": phasedHalt,
		"track on ios":          iosTrack,
		"version with a slash":  ios(OpSubmit, "1/2", "45"),
	}
	for name, a := range bad {
		if err := a.Validate(); !errors.Is(err, ErrInvalidAction) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestProductionActions(t *testing.T) {
	if !android(OpRollout, "production", 0.2, 45).Production() || android(OpPromote, "beta", 0, 45).Production() || !ios(OpHalt, "1.0", "").Production() {
		t.Fatal("production means Play's production track and every iOS action")
	}
}

func TestCanonicalBindsEveryField(t *testing.T) {
	a := android(OpPromote, "production", 0.1, 45)
	a.RequestedBy, a.RequestedAt = "p", "2026-12-26T00:00:00Z"
	b1, d1, err := a.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if _, d2, _ := a.Canonical(); d1 != d2 {
		t.Fatal("the same action hashed differently")
	}
	a.UserFraction = 0.2
	if _, d3, _ := a.Canonical(); d3 == d1 {
		t.Fatal("a changed share kept the digest")
	}
	back, err := ParseAction(b1)
	if err != nil || back.UserFraction != 0.1 || back.Track != "production" {
		t.Fatalf("parsed = %+v %v", back, err)
	}
}

func TestActionsMapToStoreCalls(t *testing.T) {
	cases := []struct {
		a      Action
		status play.Status
	}{
		{android(OpPromote, "production", 0.1, 45), play.StatusInProgress},
		{android(OpPromote, "beta", 0, 45), play.StatusCompleted},
		{android(OpHalt, "production", 0.1, 45), play.StatusHalted},
		{android(OpResume, "production", 0.1, 45), play.StatusInProgress},
		{android(OpComplete, "production", 0, 45), play.StatusCompleted},
	}
	for _, c := range cases {
		if got := c.a.PlayRelease(); got.Status != c.status || got.UserFraction != c.a.UserFraction {
			t.Errorf("%s: release = %+v", c.a.Op, got)
		}
	}
	if ios(OpHalt, "1", "").PhasedState() != appstore.PhasedPaused || ios(OpResume, "1", "").PhasedState() != appstore.PhasedActive ||
		ios(OpComplete, "1", "").PhasedState() != appstore.PhasedComplete {
		t.Fatal("phased states")
	}
	if AuditAction(OpResume) != "store_release.rollout" || AuditAction(OpHalt) != "store_release.halt" || AuditAction(OpUpload) != "store_release.upload" {
		t.Fatal("audit actions")
	}
	if AndroidBuild([]int64{46, 45}) != "45+46" {
		t.Fatal("android build")
	}
}
