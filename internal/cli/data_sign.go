package cli

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

func dataSign(ctx context.Context, rev string, args []string, env Env) error {
	fs := flags("data sign", env)
	keyFile := fs.String("key", "", "the content key to sign with")
	dir := fs.String("dir", env.WorkDir, "the project root")
	file := fs.String("file", "", "the data file the revision must match (default data.json in --dir, if present)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"key": *keyFile}); err != nil {
		return err
	}
	number, err := strconv.Atoi(strings.TrimPrefix(rev, "#"))
	if err != nil || number < 1 {
		return fmt.Errorf("%q is not a revision number", rev)
	}
	explicit := *file != ""
	if !explicit {
		*file = filepath.Join(*dir, "data.json")
	}
	var local *dataFile
	if f, err := readDataFile(*file); err == nil {
		local = &f
	} else if explicit || !errors.Is(err, os.ErrNotExist) {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	payload, info, err := fetchRevision(ctx, c, project.AppID, number)
	if err != nil {
		return err
	}
	m, err := signing.ParseDataManifest(payload)
	if err != nil {
		return fmt.Errorf("refusing to sign: %w", err)
	}
	if m.AppID != project.AppID.String() || m.RevisionID != info.Id.String() {
		return errors.New("refusing to sign: the manifest is for another app or revision")
	}
	if local != nil {
		if err := matchDataFile(m, *local); err != nil {
			return fmt.Errorf("refusing to sign: the revision does not match %s: %w", *file, err)
		}
	}
	key, err := readPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	e := signing.NewEnvelope(signing.DataType, payload)
	if err := e.Sign(key); err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	res, err := c.SignDataRevisionWithBodyWithResponse(ctx, project.AppID, number, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Signed revision #%d (%s@%d, %s: %d values, %d flags, %d resources; root v%d).\n", number, m.Schema.Name, m.Schema.Major,
		m.Platform, len(m.Config), len(m.Flags), len(m.Resources), deref(res.JSON200.Data.RootVersion))
	return nil
}

// matchDataFile checks a manifest against the local file: target, every
// value the file sets, the flags and the resource paths.
func matchDataFile(m *signing.DataManifest, f dataFile) error {
	if m.Platform != f.Platform || m.Schema != f.Schema {
		return fmt.Errorf("it is for %s %s@%d, the file for %s %s@%d", m.Platform, m.Schema.Name, m.Schema.Major, f.Platform, f.Schema.Name, f.Schema.Major)
	}
	for k, v := range f.Values {
		got, ok := m.Config[k]
		if !ok || !sameJSON(got.Value, v) {
			return fmt.Errorf("value %q differs", k)
		}
	}
	want := slices.Clone(f.Flags)
	if want == nil {
		want = []signing.Flag{}
	}
	slices.SortFunc(want, func(a, b signing.Flag) int { return strings.Compare(a.Key, b.Key) })
	a, errA := json.Marshal(m.Flags, json.Deterministic(true))
	b, errB := json.Marshal(want, json.Deterministic(true))
	if errA != nil || errB != nil || !sameJSON(a, b) {
		return errors.New("the flags differ")
	}
	var paths, local []string
	for _, r := range m.Resources {
		paths = append(paths, r.Path)
	}
	for _, r := range f.Resources {
		local = append(local, r.Path)
	}
	slices.Sort(local)
	if !slices.Equal(paths, local) {
		return errors.New("the resource paths differ")
	}
	return nil
}

// sameJSON compares two JSON texts by meaning: integers exactly, everything
// else in canonical form (RFC 8785).
// shortcut: integers nested in json values or flags compare as doubles, so
// ones above 2^53 can look equal; compare exactly if that ever matters.
func sameJSON(a, b []byte) bool {
	x, errX := strconv.ParseInt(string(bytes.TrimSpace(a)), 10, 64)
	y, errY := strconv.ParseInt(string(bytes.TrimSpace(b)), 10, 64)
	if errX == nil || errY == nil {
		return errX == nil && errY == nil && x == y
	}
	ca, cb := jsontext.Value(slices.Clone(a)), jsontext.Value(slices.Clone(b))
	return ca.Canonicalize() == nil && cb.Canonicalize() == nil && bytes.Equal(ca, cb)
}

// apiRaw hands JSON bytes to the generated client's json.RawMessage fields.
func apiRaw(b []byte) stdjson.RawMessage { return stdjson.RawMessage(b) }
