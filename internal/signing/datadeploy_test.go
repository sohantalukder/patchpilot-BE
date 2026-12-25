package signing

import (
	"errors"
	"strings"
	"testing"
)

func TestDataDeploymentRoundTripAndDeviceChecks(t *testing.T) {
	d := DataDeployment{DeploymentVersion: 1, DeploymentID: "0190a000-0000-7000-8000-000000000501", AppID: "0190a000-0000-7000-8000-00000000000a",
		Platform: "ios", Schema: SchemaRef{Name: "main", Major: 2}, Channel: "production", Generation: 3, Action: ActionActivate,
		RevisionID: "0190a000-0000-7000-8000-000000000401", ContentDigest: sha256Hex([]byte("data")), RolloutBasisPoints: 100,
		RolloutSeed: "seed-0190a000-0501", NotBefore: "2027-05-01T00:00:00Z", ExpiresAt: "2027-08-01T00:00:00Z", PolicyVersion: 1,
		ApprovalDigest: strings.Repeat("d", 64)}
	b, err := BuildDataDeployment(d)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseDataDeployment(b)
	if err != nil || got.NotBeforeTime().IsZero() {
		t.Fatalf("parse: %v", err)
	}
	if err := got.CheckDevice(d.AppID, "ios", d.Schema, "production", 2, []byte("data")); err != nil {
		t.Fatalf("device check: %v", err)
	}
	if err := got.CheckDevice(d.AppID, "ios", SchemaRef{Name: "main", Major: 1}, "production", 2, nil); !errors.Is(err, ErrTarget) {
		t.Fatalf("other major: %v", err)
	}
	d.ExpiresAt = "2028-06-01T00:00:00Z"
	if _, err := BuildDataDeployment(d); !errors.Is(err, ErrParse) {
		t.Fatalf("window over 366 days: %v", err)
	}
}
