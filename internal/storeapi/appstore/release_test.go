package appstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

func TestTestFlightGroup(t *testing.T) {
	c, fake, appID := newClient(t)
	group := fake.AddBetaGroup(appID, "QA")
	b := uploadBuild(t, c, appID, "45")
	if err := c.AddToBetaGroup(context.Background(), appID, b.ID, "QA"); err != nil {
		t.Fatal(err)
	}
	if got := fake.BetaGroupBuilds(group); len(got) != 1 || got[0] != b.ID {
		t.Fatalf("group builds %v", got)
	}
	if err := c.AddToBetaGroup(context.Background(), appID, b.ID, "qa"); !errors.Is(err, appstore.ErrBetaGroupNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestVersionSubmitAndPhasedRelease(t *testing.T) {
	c, fake, appID := newClient(t)
	ctx := context.Background()
	b := uploadBuild(t, c, appID, "45")

	v, err := c.EnsureVersion(ctx, appID, "1.2.0")
	if err != nil || v.State != "PREPARE_FOR_SUBMISSION" {
		t.Fatalf("EnsureVersion = %+v, %v", v, err)
	}
	again, err := c.EnsureVersion(ctx, appID, "1.2.0")
	if err != nil || again.ID != v.ID {
		t.Fatalf("EnsureVersion did not reuse: %+v, %v", again, err)
	}
	if got, err := c.VersionBuild(ctx, v.ID); got != nil || err != nil {
		t.Fatalf("VersionBuild before attach = %+v, %v", got, err)
	}
	if err := c.AttachBuild(ctx, v.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := c.VersionBuild(ctx, v.ID); err != nil || got == nil || got.ID != b.ID || got.BuildNumber != "45" {
		t.Fatalf("VersionBuild = %+v, %v", got, err)
	}
	if list, err := c.Versions(ctx, appID); err != nil || len(list) != 1 || list[0].ID != v.ID || list[0].VersionString != "1.2.0" {
		t.Fatalf("Versions = %+v, %v", list, err)
	}

	sub, err := c.SubmitForReview(ctx, appID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	subs := fake.Submissions()
	if len(subs) != 1 || subs[0].ID != sub || subs[0].State != "WAITING_FOR_REVIEW" || subs[0].Versions[0] != v.ID {
		t.Fatalf("submissions %+v", subs)
	}
	if got, _ := c.Version(ctx, v.ID); got.State != "WAITING_FOR_REVIEW" {
		t.Fatalf("version state %q", got.State)
	}

	if p, err := c.PhasedRelease(ctx, v.ID); p != nil || err != nil {
		t.Fatalf("PhasedRelease before start = %+v, %v", p, err)
	}
	if _, err := c.SetPhasedRelease(ctx, v.ID, appstore.PhasedPaused); !errors.Is(err, appstore.ErrInvalid) {
		t.Fatalf("pausing before start: %v", err)
	}
	for _, st := range []appstore.PhasedState{appstore.PhasedActive, appstore.PhasedPaused, appstore.PhasedActive, appstore.PhasedComplete} {
		p, err := c.SetPhasedRelease(ctx, v.ID, st)
		if err != nil || p.State != st || fake.Phased(v.ID).State != string(st) {
			t.Fatalf("%s: %+v, %v", st, p, err)
		}
	}
	if _, err := c.SetPhasedRelease(ctx, v.ID, appstore.PhasedActive); err == nil {
		t.Fatal("a completed phased release moved again")
	}
	p, err := c.PhasedRelease(ctx, v.ID)
	if err != nil || p.State != appstore.PhasedComplete || p.CurrentDayNumber != 1 {
		t.Fatalf("PhasedRelease = %+v, %v", p, err)
	}
}

func TestSubmitReusesAnOpenSubmission(t *testing.T) {
	c, fake, appID := newClient(t)
	ctx := context.Background()
	b := uploadBuild(t, c, appID, "45")
	v, _ := c.EnsureVersion(ctx, appID, "1.2.0")
	if err := c.AttachBuild(ctx, v.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	fake.AddOpenSubmission(appID, v.ID)
	if _, err := c.SubmitForReview(ctx, appID, v.ID); err != nil {
		t.Fatal(err)
	}
	if subs := fake.Submissions(); len(subs) != 1 || subs[0].State != "WAITING_FOR_REVIEW" {
		t.Fatalf("submissions %+v", subs)
	}
}
