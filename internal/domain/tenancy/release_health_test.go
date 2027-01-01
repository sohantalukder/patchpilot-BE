package tenancy

import (
	"errors"
	"testing"
	"time"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

func TestReleaseStages(t *testing.T) {
	row := func(v string, recent int64) tenantstore.ListReleaseHealthRow {
		return tenantstore.ListReleaseHealthRow{AppVersion: v, RecentSessions: recent, RecentTotal: 100}
	}
	// Newest first, as the query returns them.
	got := withStages([]tenantstore.ListReleaseHealthRow{row("4.3.1-beta", 3), row("4.3.0", 64), row("4.2.1", 28), row("4.2.0", 4), row("4.1.0", 1)})
	want := []string{StageLow, StageAdopted, StageAdopted, StageReplaced, StageReplaced}
	for i, h := range got {
		if h.Stage != want[i] {
			t.Errorf("%s: stage %s, want %s", h.Version, h.Stage, want[i])
		}
	}
	if got[1].Adoption != 0.64 {
		t.Errorf("adoption = %v", got[1].Adoption)
	}
	quiet := withStages([]tenantstore.ListReleaseHealthRow{{AppVersion: "1.0"}})
	if quiet[0].Adoption != 0 || quiet[0].Stage != StageLow {
		t.Errorf("no recent sessions = %+v", quiet[0])
	}
}

func TestCheckHealthFilter(t *testing.T) {
	now := time.Date(2027, 1, 14, 18, 0, 0, 0, time.UTC)
	f := HealthFilter{}
	since, err := checkHealthFilter(&f, now)
	if err != nil || f.Days != 14 || !since.Time.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("default = %v, %v, %v", since, f, err)
	}
	for _, bad := range []HealthFilter{{Days: 91}, {Days: -1}, {Platform: "web"}, {Channel: string(make([]rune, 101))}} {
		if _, err := checkHealthFilter(&bad, now); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%+v: err = %v", bad, err)
		}
	}
}
