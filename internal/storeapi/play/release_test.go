package play_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

func TestRolloutFromDraftToCompleted(t *testing.T) {
	c, fake := newClient(t)
	ctx := context.Background()
	old, err := c.Upload(ctx, pkg, bytes.NewReader([]byte("v1")), 2, "production", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	code, err := c.Upload(ctx, pkg, bytes.NewReader([]byte("v2")), 2, "internal", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	codes := []int64{code}
	steps := []play.Release{
		{VersionCodes: codes, Status: play.StatusDraft, Priority: priority(4)},
		{VersionCodes: codes, Status: play.StatusInProgress, UserFraction: 0.1},
		{VersionCodes: codes, Status: play.StatusInProgress, UserFraction: 0.5},
		{VersionCodes: codes, Status: play.StatusHalted, UserFraction: 0.5},
		{VersionCodes: codes, Status: play.StatusInProgress, UserFraction: 0.5},
		{VersionCodes: codes, Status: play.StatusCompleted},
	}
	for _, step := range steps {
		if err := c.SetRelease(ctx, pkg, "production", step); err != nil {
			t.Fatalf("%s %.1f: %v", step.Status, step.UserFraction, err)
		}
		rs := fake.Releases(pkg, "production")
		got := rs[len(rs)-1]
		if got.Status != string(step.Status) || got.UserFraction != step.UserFraction || got.InAppUpdatePriority != 4 {
			t.Fatalf("after %s: %+v", step.Status, got)
		}
		// The old completed release keeps serving everyone else until the new one completes.
		wantOld := step.Status != play.StatusCompleted
		if hasOld := len(rs) == 2 && rs[0].VersionCodes[0] == old && rs[0].Status == "completed"; hasOld != wantOld {
			t.Fatalf("after %s the old release is kept=%v: %+v", step.Status, hasOld, rs)
		}
	}

	tracks, err := c.Tracks(ctx, pkg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range tracks {
		if tr.Name == "production" && (len(tr.Releases) != 1 || tr.Releases[0].Status != play.StatusCompleted || *tr.Releases[0].Priority != 4) {
			t.Fatalf("Tracks production = %+v", tr)
		}
	}
	if s := fake.Stats(); s.EditsDeleted != 1 || fake.OpenEdits() != 0 {
		t.Fatalf("Tracks must delete its edit: %+v", s)
	}
}

func TestPriorityIsFixedOnceRolledOut(t *testing.T) {
	c, _ := newClient(t)
	ctx := context.Background()
	code, err := c.Upload(ctx, pkg, bytes.NewReader([]byte("v1")), 2, "production",
		play.Release{Status: play.StatusInProgress, UserFraction: 0.2, Priority: priority(3)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = c.SetRelease(ctx, pkg, "production", play.Release{VersionCodes: []int64{code}, Status: play.StatusInProgress, UserFraction: 0.5, Priority: priority(5)})
	if !errors.Is(err, play.ErrInvalidRelease) {
		t.Fatalf("err = %v", err)
	}
	if err := c.SetRelease(ctx, pkg, "production", play.Release{VersionCodes: []int64{code}, Status: play.StatusInProgress, UserFraction: 0.5, Priority: priority(3)}); err != nil {
		t.Fatalf("same priority: %v", err)
	}
}

func TestReleaseRulesAreCheckedBeforeAnyCall(t *testing.T) {
	c, fake := newClient(t)
	codes := []int64{100}
	for name, r := range map[string]play.Release{
		"no codes":              {Status: play.StatusCompleted},
		"no status":             {VersionCodes: codes},
		"unknown status":        {VersionCodes: codes, Status: "live"},
		"in progress, no share": {VersionCodes: codes, Status: play.StatusInProgress},
		"share of 1":            {VersionCodes: codes, Status: play.StatusInProgress, UserFraction: 1},
		"halted, no share":      {VersionCodes: codes, Status: play.StatusHalted},
		"completed with share":  {VersionCodes: codes, Status: play.StatusCompleted, UserFraction: 0.5},
		"draft with share":      {VersionCodes: codes, Status: play.StatusDraft, UserFraction: 0.5},
		"priority 6":            {VersionCodes: codes, Status: play.StatusCompleted, Priority: priority(6)},
		"priority -1":           {VersionCodes: codes, Status: play.StatusCompleted, Priority: priority(-1)},
	} {
		if err := c.SetRelease(context.Background(), pkg, "production", r); !errors.Is(err, play.ErrInvalidRelease) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if s := fake.Stats(); s.EditsInserted != 0 {
		t.Fatalf("a call was made: %+v", s)
	}
}

func TestPromoteKeepsTheTestingTrack(t *testing.T) {
	c, fake := newClient(t)
	ctx := context.Background()
	code, err := c.Upload(ctx, pkg, bytes.NewReader([]byte("v1")), 2, "beta", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetRelease(ctx, pkg, "production", play.Release{VersionCodes: []int64{code}, Status: play.StatusInProgress, UserFraction: 0.1, Priority: priority(2)}); err != nil {
		t.Fatal(err)
	}
	if len(fake.Releases(pkg, "beta")) != 1 || fake.Releases(pkg, "production")[0].InAppUpdatePriority != 2 {
		t.Fatalf("beta %+v production %+v", fake.Releases(pkg, "beta"), fake.Releases(pkg, "production"))
	}
}
