package main

import (
	"testing"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
)

func TestAllowed(t *testing.T) {
	tests := []struct {
		cmd     string
		env     config.Env
		wantErr bool
	}{
		{"up", config.Production, false},
		{"status", config.Production, false},
		{"down", config.Development, false},
		{"down", config.Test, false},
		{"down", config.Staging, true},
		{"down", config.Production, true},
		{"reset", config.Development, true},
	}
	for _, tt := range tests {
		if err := allowed(tt.cmd, tt.env); (err != nil) != tt.wantErr {
			t.Errorf("allowed(%q, %q) err = %v, wantErr %v", tt.cmd, tt.env, err, tt.wantErr)
		}
	}
}
