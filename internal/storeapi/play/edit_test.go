package play_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

func TestAnEndedEditIsRetriedOnce(t *testing.T) {
	c, fake := newClient(t)
	fake.ConflictOnNextCommits(1)
	code, err := c.Upload(context.Background(), pkg, bytes.NewReader([]byte("aab")), 3, "internal", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := fake.Stats(); s.EditsInserted != 2 || s.EditsCommitted != 1 {
		t.Fatalf("stats %+v", s)
	}
	if rs := fake.Releases(pkg, "internal"); len(rs) != 1 || rs[0].VersionCodes[0] != code {
		t.Fatalf("internal track %+v, code %d", rs, code)
	}
}

func TestASecondConflictGivesUp(t *testing.T) {
	c, fake := newClient(t)
	fake.ConflictOnNextCommits(2)
	_, err := c.Upload(context.Background(), pkg, bytes.NewReader([]byte("aab")), 3, "internal", play.Release{Status: play.StatusCompleted}, nil)
	if !errors.Is(err, play.ErrEditConflict) {
		t.Fatalf("err = %v", err)
	}
	if s := fake.Stats(); s.EditsInserted != 2 || s.EditsCommitted != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestAReviewInProgressIsNeverCancelled(t *testing.T) {
	c, fake := newClient(t)
	code, err := c.Upload(context.Background(), pkg, bytes.NewReader([]byte("aab")), 3, "internal", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake.SetReviewInProgress(true)
	err = c.SetRelease(context.Background(), pkg, "production", play.Release{VersionCodes: []int64{code}, Status: play.StatusInProgress, UserFraction: 0.1})
	if !errors.Is(err, play.ErrReviewInProgress) {
		t.Fatalf("err = %v", err)
	}
	if s := fake.Stats(); s.ReviewsCancelled != 0 {
		t.Fatalf("a review was cancelled: %+v", s)
	}
	if len(fake.Releases(pkg, "production")) != 0 || fake.OpenEdits() != 0 {
		t.Fatal("the refused change was applied or its edit left open")
	}
}
