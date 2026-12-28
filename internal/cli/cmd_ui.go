package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

const uiUsage = `usage:
  patchpilot ui validate <screen.json>... [--catalog <n>]
                                       check ui-v1 screens offline (grammar, limits, catalog); bindings and
                                       image paths are checked on the device against the revision
`

// ui handles the ui commands (ADR-0035). Screens ship as data resources at ui/<screen>.json.
func ui(_ context.Context, args []string, env Env) error {
	if len(args) == 0 || args[0] != "validate" {
		fmt.Fprint(env.Stderr, uiUsage)
		return errUsage
	}
	files := args[1:]
	for i, a := range files {
		if strings.HasPrefix(a, "-") {
			files = files[:i]
			break
		}
	}
	fs := flags("ui validate", env)
	catalog := fs.Int("catalog", 1, "the newest catalog version your store builds render")
	if err := parse(fs, args[1+len(files):]); err != nil {
		return err
	}
	if len(files) == 0 {
		fmt.Fprint(env.Stderr, uiUsage)
		return errUsage
	}
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := checkScreenFile(path, b, *catalog); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "%s: ok\n", path)
	}
	return nil
}

// checkScreenFile parses a screen and checks that its id matches the file name, since devices load
// ui/<id>.json for screen <id>.
func checkScreenFile(path string, b []byte, catalog int) error {
	s, err := signing.ParseScreen(b, catalog)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if want := strings.TrimSuffix(filepath.Base(path), ".json"); s.ID != want {
		return fmt.Errorf("%s: the screen id is %q, but devices look for it as ui/%s.json", path, s.ID, s.ID)
	}
	return nil
}

// isScreenFile reports whether a resource file is a screen: a .json file in a folder named ui.
func isScreenFile(path string) bool {
	return filepath.Base(filepath.Dir(path)) == "ui" && strings.EqualFold(filepath.Ext(path), ".json")
}
