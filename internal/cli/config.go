package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Environment variables override the config file; CI uses them instead of `login`.
const (
	envToken  = "PATCHPILOT_TOKEN"
	envAPIURL = "PATCHPILOT_API_URL"
)

// userConfig is the credentials file. It is written with mode 0600.
type userConfig struct {
	APIURL string `json:"apiUrl"`
	Token  string `json:"token"`
}

func configPath(env Env) string { return filepath.Join(env.ConfigDir, "config.json") }

// loadConfig reads the config file, then applies environment overrides.
// A missing file is not an error; missing values are reported by credentials.
func loadConfig(env Env) (userConfig, error) {
	var c userConfig
	b, err := os.ReadFile(configPath(env))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return c, err
	default:
		if err := json.Unmarshal(b, &c); err != nil {
			return c, fmt.Errorf("%s is not valid JSON: %w", configPath(env), err)
		}
	}
	if v := env.Getenv(envAPIURL); v != "" {
		c.APIURL = v
	}
	if v := env.Getenv(envToken); v != "" {
		c.Token = v
	}
	return c, nil
}

// credentials returns the API URL and token or explains how to provide them.
func credentials(env Env) (userConfig, error) {
	c, err := loadConfig(env)
	if err != nil {
		return c, err
	}
	if c.APIURL == "" || c.Token == "" {
		return c, errors.New("not logged in: run `patchpilot login --api-url <url>` or set PATCHPILOT_API_URL and PATCHPILOT_TOKEN")
	}
	return c, checkAPIURL(c.APIURL)
}

// saveConfig writes the file with mode 0600 in a 0700 directory, replacing it atomically.
func saveConfig(env Env, c userConfig) error {
	if err := os.MkdirAll(env.ConfigDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(env.ConfigDir, "config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), configPath(env))
}
