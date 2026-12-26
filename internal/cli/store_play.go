package cli

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// storePromote puts a version code on a Play track, as a staged rollout
// when --rollout is below 100. Production asks PatchPilot first.
func storePromote(ctx context.Context, args []string, env Env) error {
	fs := flags("store promote", env)
	var f storeFlags
	f.register(fs, env, true)
	to := fs.String("to", "", "the Play track, e.g. production")
	code := fs.Int64("version-code", 0, "the version code to promote")
	rollout := fs.Float64("rollout", 100, "the share of users, in percent (above 0, up to 100)")
	priority := fs.Int64("priority", -1, "the in-app update priority, 0 to 5 (-1 leaves it unset)")
	notes := fs.String("notes", "", "a text file with the release notes")
	notesLanguage := fs.String("notes-language", "en-US", "the release notes' language")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"to": *to}); err != nil {
		return err
	}
	switch {
	case f.platform != "android":
		fmt.Fprintln(fs.Output(), "promote is for --platform android; for iOS use `patchpilot store submit`")
		return errUsage
	case *code < 1:
		fmt.Fprintln(fs.Output(), "--version-code is required")
		return errUsage
	case *rollout <= 0 || *rollout > 100:
		fmt.Fprintln(fs.Output(), "--rollout must be above 0 and at most 100")
		return errUsage
	case *priority < -1 || *priority > 5:
		fmt.Fprintln(fs.Output(), "--priority must be 0 to 5")
		return errUsage
	}
	n, err := readNotes(*notes, *notesLanguage)
	if err != nil {
		return err
	}
	p, err := openPlay(ctx, env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f)
	if err != nil {
		return err
	}
	r := play.Release{VersionCodes: []int64{*code}, Status: play.StatusCompleted, Notes: n}
	if *rollout < 100 {
		r.Status, r.UserFraction = play.StatusInProgress, *rollout/100
	}
	if *priority >= 0 {
		r.Priority = priority
	}
	in := playAction("promote", *to, r)
	in.InAppUpdatePriority = r.Priority
	return s.approved(ctx, in, fmt.Sprintf("promote version code %d to %s at %s", *code, *to, percent(r)), func() error {
		if err := p.SetRelease(ctx, s.storeID, *to, r); err != nil {
			return fmt.Errorf("google play: %w", err)
		}
		fmt.Fprintf(env.Stdout, "Promoted version code %d to %s at %s.\n", *code, *to, percent(r))
		s.reportPlay(ctx, "promote", *to, r)
		return nil
	})
}

// rolloutAndroid changes the staged release on a track: a new share, halt,
// resume or complete. The release is read from Play, so the version codes
// are the ones actually rolling out.
func rolloutAndroid(ctx context.Context, env Env, f storeFlags, track, op string, pct float64) error {
	p, err := openPlay(ctx, env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f)
	if err != nil {
		return err
	}
	tracks, err := p.Tracks(ctx, s.storeID)
	if err != nil {
		return fmt.Errorf("google play: %w", err)
	}
	cur, err := stagedRelease(tracks, track, op)
	if err != nil {
		return err
	}
	r := play.Release{VersionCodes: cur.VersionCodes, Status: play.StatusInProgress, UserFraction: cur.UserFraction}
	event := op
	switch op {
	case "rollout":
		r.UserFraction = pct / 100
	case "halt":
		r.Status = play.StatusHalted
	case "resume":
		event = "rollout"
	case "complete":
		r.Status, r.UserFraction = play.StatusCompleted, 0
	}
	what := fmt.Sprintf("%s version code %s on %s (%s)", op, buildOf(r.VersionCodes), track, percent(r))
	return s.approved(ctx, playAction(op, track, r), what, func() error {
		if err := p.SetRelease(ctx, s.storeID, track, r); err != nil {
			return fmt.Errorf("google play: %w", err)
		}
		fmt.Fprintf(env.Stdout, "Done: %s.\n", what)
		s.reportPlay(ctx, event, track, r)
		return nil
	})
}

// stagedRelease finds the release op applies to: the halted one for
// resume, the rolling one for halt, either for a new share or complete.
func stagedRelease(tracks []play.Track, track, op string) (play.Release, error) {
	want := []play.Status{play.StatusInProgress, play.StatusHalted}
	switch op {
	case "halt":
		want = []play.Status{play.StatusInProgress}
	case "resume":
		want = []play.Status{play.StatusHalted}
	}
	for _, t := range tracks {
		if t.Name != track {
			continue
		}
		for _, r := range t.Releases {
			if slices.Contains(want, r.Status) {
				return r, nil
			}
		}
		return play.Release{}, fmt.Errorf("the %s track on Play has no staged rollout to %s", track, op)
	}
	return play.Release{}, fmt.Errorf("%w: %q", play.ErrTrackNotFound, track)
}

// playAction is the approval check's description of a Play release change.
func playAction(op, track string, r play.Release) apiclient.StoreActionInput {
	codes := r.VersionCodes
	in := apiclient.StoreActionInput{Op: apiclient.StoreActionInputOp(op), Track: &track, VersionCodes: &codes}
	if r.UserFraction != 0 {
		in.UserFraction = &r.UserFraction
	}
	return in
}

func (s *storeSession) reportPlay(ctx context.Context, event, track string, r play.Release) {
	build := buildOf(r.VersionCodes)
	rep := reportOf(event, s.knownVersion(ctx, build), build, track, androidStatus(r.Status))
	if r.UserFraction != 0 {
		rep.RolloutFraction = &r.UserFraction
	}
	if r.Priority != nil {
		v := int(*r.Priority)
		rep.InAppUpdatePriority = &v
	}
	s.report(ctx, rep)
}

func reportOf(event, version, build, track string, status apiclient.StoreReleaseStatus) apiclient.ReportStoreReleaseRequest {
	return apiclient.ReportStoreReleaseRequest{Event: apiclient.ReportStoreReleaseRequestEvent(event), Version: version, Build: build, Track: track, Status: status}
}

// androidStatus maps a Play release status to PatchPilot's.
func androidStatus(st play.Status) apiclient.StoreReleaseStatus {
	switch st {
	case play.StatusInProgress:
		return apiclient.StoreReleaseStatusInProgress
	case play.StatusHalted:
		return apiclient.StoreReleaseStatusHalted
	case play.StatusCompleted:
		return apiclient.StoreReleaseStatusCompleted
	}
	return apiclient.StoreReleaseStatusDraft
}

// buildOf names version codes the way PatchPilot does: sorted, joined with '+'.
func buildOf(codes []int64) string {
	c := slices.Clone(codes)
	slices.Sort(c)
	parts := make([]string, len(c))
	for i, v := range c {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, "+")
}

func percent(r play.Release) string {
	if r.Status == play.StatusCompleted {
		return "100%"
	}
	return strconv.FormatFloat(math.Round(r.UserFraction*1000)/10, 'f', -1, 64) + "%"
}
