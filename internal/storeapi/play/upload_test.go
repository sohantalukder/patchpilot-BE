package play_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

func TestUploadSendsChunksAndReleasesOnTheTrack(t *testing.T) {
	c, fake := newClient(t)
	aab := bytes.Repeat([]byte("aab!"), (9<<20)/4) // 9 MiB: three 4 MiB chunks
	var last, calls int64
	code, err := c.Upload(context.Background(), pkg, bytes.NewReader(aab), int64(len(aab)), "internal",
		play.Release{Status: play.StatusCompleted, Notes: []play.Note{{Language: "en-US", Text: "Fixes"}}},
		func(sent, total int64) {
			calls++
			if total != int64(len(aab)) || sent < last {
				t.Errorf("progress(%d, %d) after %d", sent, total, last)
			}
			last = sent
		})
	if err != nil {
		t.Fatal(err)
	}
	if code != 100 || !bytes.Equal(fake.Bundle(pkg, code), aab) {
		t.Fatalf("version code %d, bundle stored %v", code, fake.Bundle(pkg, code) != nil)
	}
	if s := fake.Stats(); s.UploadChunks != 3 || s.EditsCommitted != 1 || s.EditsInserted != 1 {
		t.Fatalf("stats %+v", s)
	}
	if last != int64(len(aab)) || calls < 2 {
		t.Fatalf("progress ended at %d after %d calls", last, calls)
	}
	rs := fake.Releases(pkg, "internal")
	if len(rs) != 1 || rs[0].Status != "completed" || rs[0].VersionCodes[0] != 100 || rs[0].ReleaseNotes[0].Text != "Fixes" {
		t.Fatalf("internal track %+v", rs)
	}
	if fake.OpenEdits() != 0 {
		t.Fatal("an edit was left open")
	}
}

func TestSmallUploadIsOneRequest(t *testing.T) {
	c, fake := newClient(t)
	code, err := c.Upload(context.Background(), pkg, bytes.NewReader([]byte("tiny")), 4, "alpha", play.Release{Status: play.StatusDraft}, nil)
	if err != nil || code != 100 || string(fake.Bundle(pkg, 100)) != "tiny" {
		t.Fatalf("code %d, err %v", code, err)
	}
}

func TestUploadToAnUnknownAppSaysCreateItByHand(t *testing.T) {
	c, _ := newClient(t)
	_, err := c.Upload(context.Background(), "com.example.missing", bytes.NewReader([]byte("x")), 1, "internal", play.Release{Status: play.StatusCompleted}, nil)
	if !errors.Is(err, play.ErrAppNotFound) || err.Error() != "app not found in Play Console: create it and upload the first build by hand" {
		t.Fatalf("err = %v", err)
	}
}

func TestUploadToAnUnknownTrackDeletesTheEdit(t *testing.T) {
	c, fake := newClient(t)
	_, err := c.Upload(context.Background(), pkg, bytes.NewReader([]byte("x")), 1, "nightly", play.Release{Status: play.StatusCompleted}, nil)
	if !errors.Is(err, play.ErrTrackNotFound) {
		t.Fatalf("err = %v", err)
	}
	if s := fake.Stats(); s.EditsDeleted != 1 || s.EditsCommitted != 0 || fake.OpenEdits() != 0 {
		t.Fatalf("stats %+v, open %d", s, fake.OpenEdits())
	}
}
