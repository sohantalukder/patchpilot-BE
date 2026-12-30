package main

import (
	"slices"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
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

// The ingest-api gauge that alerts on missing partitions must cover the same tables.
func TestPartitionGaugeCoversDayTables(t *testing.T) {
	var parents []string
	for _, d := range dayTables {
		parents = append(parents, d.parent)
	}
	if !slices.Equal(parents, monitor.PartitionedByDay) {
		t.Errorf("dayTables %v, monitor.PartitionedByDay %v", parents, monitor.PartitionedByDay)
	}
}
