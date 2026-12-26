package play

import (
	"context"
	"fmt"
	"slices"

	"google.golang.org/api/androidpublisher/v3"
)

// Status is a Play release status.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusInProgress Status = "inProgress"
	StatusHalted     Status = "halted"
	StatusCompleted  Status = "completed"
)

// Release is one release on a track.
type Release struct {
	VersionCodes []int64
	Status       Status
	// UserFraction is the staged rollout share, 0 < f < 1, and only with inProgress or halted.
	UserFraction float64
	// Priority is the in-app update priority, 0 to 5. Play fixes it once a
	// release is out of draft, so nil keeps whatever the release has.
	Priority *int64
	Name     string
	Notes    []Note
}

// Note is release notes in one language (a BCP-47 tag such as "en-US").
type Note struct {
	Language string
	Text     string
}

// Track is one track and its active releases. Names come from Play
// ("production", "beta", "alpha", "internal" or a custom closed track).
type Track struct {
	Name     string
	Releases []Release
}

func (r Release) validate() error {
	switch r.Status {
	case StatusDraft, StatusCompleted:
		if r.UserFraction != 0 {
			return fmt.Errorf("%w: a rollout share needs status inProgress or halted", ErrInvalidRelease)
		}
	case StatusInProgress, StatusHalted:
		if r.UserFraction <= 0 || r.UserFraction >= 1 {
			return fmt.Errorf("%w: the rollout share must be above 0 and below 1", ErrInvalidRelease)
		}
	default:
		return fmt.Errorf("%w: unknown status %q", ErrInvalidRelease, r.Status)
	}
	if r.Priority != nil && (*r.Priority < 0 || *r.Priority > 5) {
		return fmt.Errorf("%w: the in-app update priority must be 0 to 5", ErrInvalidRelease)
	}
	return nil
}

// Tracks reads every track of the app through an edit that is then deleted.
func (c *Client) Tracks(ctx context.Context, pkg string) ([]Track, error) {
	var out []Track
	err := c.inEdit(ctx, pkg, false, func(ctx context.Context, editID string) error {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		res, err := c.svc.Edits.Tracks.List(pkg, editID).Context(ctx).Do()
		if err != nil {
			return err
		}
		out = out[:0]
		for _, t := range res.Tracks {
			out = append(out, fromTrack(t))
		}
		return nil
	})
	return out, err
}

// SetRelease puts r on track and commits, in one edit. The same call
// promotes (r's version codes on a new track), changes the rollout share,
// halts, resumes and completes.
func (c *Client) SetRelease(ctx context.Context, pkg, track string, r Release) error {
	if len(r.VersionCodes) == 0 {
		return fmt.Errorf("%w: no version codes", ErrInvalidRelease)
	}
	if err := r.validate(); err != nil {
		return err
	}
	return c.inEdit(ctx, pkg, true, func(ctx context.Context, editID string) error {
		return c.putRelease(ctx, pkg, editID, track, r)
	})
}

func (c *Client) putRelease(ctx context.Context, pkg, editID, track string, r Release) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	cur, err := c.svc.Edits.Tracks.Get(pkg, editID, track).Context(ctx).Do()
	if isNotFound(err) {
		return fmt.Errorf("%w: %q", ErrTrackNotFound, track)
	}
	if err != nil {
		return err
	}
	releases, err := merge(cur.Releases, r)
	if err != nil {
		return err
	}
	_, err = c.svc.Edits.Tracks.Update(pkg, editID, track, &androidpublisher.Track{Track: track, Releases: releases}).Context(ctx).Do()
	return err
}

// merge writes r into a track's releases the way Play Console does: a
// release with the same version codes is replaced; drafts stay; the
// completed release stays to serve everyone else unless r completes; any
// other staged release is replaced by r. A draft r changes nothing else.
func merge(current []*androidpublisher.TrackRelease, r Release) ([]*androidpublisher.TrackRelease, error) {
	next := toTrackRelease(r)
	var out []*androidpublisher.TrackRelease
	for _, cur := range current {
		if sameCodes(cur.VersionCodes, r.VersionCodes) {
			if cur.Status != string(StatusDraft) && r.Priority != nil && *r.Priority != cur.InAppUpdatePriority {
				return nil, fmt.Errorf("%w: the in-app update priority is fixed once a release is out of draft", ErrInvalidRelease)
			}
			if r.Priority == nil {
				next.InAppUpdatePriority = cur.InAppUpdatePriority
			}
			if len(r.Notes) == 0 {
				next.ReleaseNotes = cur.ReleaseNotes
			}
			if r.Name == "" {
				next.Name = cur.Name
			}
			continue
		}
		keep := r.Status == StatusDraft || cur.Status == string(StatusDraft) ||
			(cur.Status == string(StatusCompleted) && r.Status != StatusCompleted)
		if keep {
			out = append(out, cur)
		}
	}
	return append(out, next), nil
}

func sameCodes(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func toTrackRelease(r Release) *androidpublisher.TrackRelease {
	tr := &androidpublisher.TrackRelease{VersionCodes: r.VersionCodes, Status: string(r.Status), UserFraction: r.UserFraction, Name: r.Name}
	if r.Priority != nil {
		tr.InAppUpdatePriority = *r.Priority
	}
	for _, n := range r.Notes {
		tr.ReleaseNotes = append(tr.ReleaseNotes, &androidpublisher.LocalizedText{Language: n.Language, Text: n.Text})
	}
	return tr
}

func fromTrack(t *androidpublisher.Track) Track {
	out := Track{Name: t.Track}
	for _, tr := range t.Releases {
		p := tr.InAppUpdatePriority
		r := Release{VersionCodes: tr.VersionCodes, Status: Status(tr.Status), UserFraction: tr.UserFraction, Priority: &p, Name: tr.Name}
		for _, n := range tr.ReleaseNotes {
			r.Notes = append(r.Notes, Note{Language: n.Language, Text: n.Text})
		}
		out.Releases = append(out.Releases, r)
	}
	return out
}
