// Package cli is the patchpilot command-line tool (P3): login, init, doctor,
// release register and status against the customer REST API with an API
// token. It never prints a token, keeps credentials in a 0600 file, and only
// talks plain HTTP to loopback addresses.
package cli

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// Env is everything the CLI touches outside itself, so tests can replace it.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	// ConfigDir holds the user config file (default: the OS user config dir + /patchpilot).
	ConfigDir string
	// WorkDir is the directory commands treat as the project root by default.
	WorkDir string
	HTTP    *http.Client
	// Stores points the store clients at fake servers. Tests only: when
	// empty they talk to Google's and Apple's own hosts.
	Stores StoreOptions
}

// StoreOptions are extra options for the Play and App Store Connect clients.
type StoreOptions struct {
	Play     []play.Option
	AppStore []appstore.Option
}

// OSEnv is the real process environment.
func OSEnv() (Env, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Env{}, err
	}
	wd, err := os.Getwd()
	if err != nil {
		return Env{}, err
	}
	return Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		ConfigDir: filepath.Join(base, "patchpilot"), WorkDir: wd, HTTP: http.DefaultClient,
	}, nil
}
