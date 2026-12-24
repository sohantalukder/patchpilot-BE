package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// projectFile links a React Native project to a PatchPilot app. It holds no
// secrets and is meant to be committed.
const projectFile = "patchpilot.json"

type projectConfig struct {
	AppID   uuid.UUID `json:"appId"`
	AppSlug string    `json:"appSlug"`
}

func loadProject(dir string) (projectConfig, error) {
	var p projectConfig
	b, err := os.ReadFile(filepath.Join(dir, projectFile))
	if errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("%s not found in %s: run `patchpilot init --app <slug>` there first", projectFile, dir)
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil || p.AppID == uuid.Nil {
		return p, fmt.Errorf("%s is not a valid PatchPilot project file", projectFile)
	}
	return p, nil
}

func saveProject(dir string, p projectConfig) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, projectFile), append(b, '\n'), 0o644)
}
