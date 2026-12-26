package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// maxNotesFile bounds a release notes file; Play allows 500 characters per language.
const maxNotesFile = 4 << 10

type uploadFlags struct {
	storeFlags
	file, track, notes, notesLanguage, status, version, build, group string
}

// storeUpload uploads a build: an .aab to a Play testing track, or an .ipa to
// App Store Connect (optionally into a TestFlight group). Uploads never need
// approval; production goes through promote or submit.
func storeUpload(ctx context.Context, args []string, env Env) error {
	fs := flags("store upload", env)
	var f uploadFlags
	f.register(fs, env, false)
	fs.StringVar(&f.file, "file", "", "the .aab (android) or .ipa (ios)")
	fs.StringVar(&f.track, "track", "", "android: the Play testing track (internal, alpha, beta or a custom closed track)")
	fs.StringVar(&f.notes, "notes", "", "android: a text file with the release notes")
	fs.StringVar(&f.notesLanguage, "notes-language", "en-US", "android: the release notes' language")
	fs.StringVar(&f.status, "status", "completed", "android: completed, or draft for an app Play hasn't published yet")
	fs.StringVar(&f.version, "version", "", "the version name, e.g. 1.2.0 (ios: required; android: recorded in PatchPilot, default the version code)")
	fs.StringVar(&f.build, "build", "", "ios: the build number (CFBundleVersion), e.g. 45")
	fs.StringVar(&f.group, "testflight-group", "", "ios: add the processed build to this TestFlight group")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := f.checkPlatform(fs); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"file": f.file}); err != nil {
		return err
	}
	if f.platform == "ios" {
		if err := required(fs, map[string]string{"version": f.version, "build": f.build}); err != nil {
			return err
		}
		return uploadIOS(ctx, env, f)
	}
	if err := required(fs, map[string]string{"track": f.track}); err != nil {
		return err
	}
	if f.track == "production" {
		fmt.Fprintln(fs.Output(), "upload to a testing track, then use `patchpilot store promote --to production`")
		return errUsage
	}
	if f.status != "completed" && f.status != "draft" {
		fmt.Fprintln(fs.Output(), "--status must be completed or draft")
		return errUsage
	}
	return uploadAndroid(ctx, env, f)
}

func uploadAndroid(ctx context.Context, env Env, f uploadFlags) error {
	notes, err := readNotes(f.notes, f.notesLanguage)
	if err != nil {
		return err
	}
	p, err := openPlay(ctx, env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f.storeFlags)
	if err != nil {
		return err
	}
	file, size, err := openBuild(f.file)
	if err != nil {
		return err
	}
	defer file.Close()
	code, err := p.Upload(ctx, s.storeID, file, size, f.track, play.Release{Status: play.Status(f.status), Notes: notes}, progress(env, f.file))
	if err != nil {
		return fmt.Errorf("google play: %w", err)
	}
	build := fmt.Sprint(code)
	fmt.Fprintf(env.Stdout, "Uploaded %s to Play's %s track as version code %s (%s).\n", f.file, f.track, build, f.status)
	s.report(ctx, reportOf("upload", or(f.version, build), build, f.track, androidStatus(play.Status(f.status))))
	return nil
}

// readNotes reads a release notes file, if one is named.
func readNotes(path, language string) ([]play.Note, error) {
	if path == "" {
		return nil, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxNotesFile {
		return nil, fmt.Errorf("%s is too long for release notes (at most %d KiB)", path, maxNotesFile>>10)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return []play.Note{{Language: language, Text: strings.TrimSpace(string(b))}}, nil
}

// openBuild opens a build file for upload and returns its size.
func openBuild(path string) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, st.Size(), nil
}
