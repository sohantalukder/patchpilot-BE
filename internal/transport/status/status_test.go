package status

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"

	commonv1 "github.com/sohantalukder/patchpilot/internal/gen/common/v1"
)

func TestGetStatusReady(t *testing.T) {
	res, err := newClient(newServer(t, stubPinger{})).GetStatus(context.Background(), connect.NewRequest(&commonv1.GetStatusRequest{}))
	if err != nil || !res.Msg.GetData().GetReady() {
		t.Fatalf("GetStatus = %v, %v; want ready", res, err)
	}
}

func TestGetStatusNotReadyHidesInternals(t *testing.T) {
	down := stubPinger{err: errors.New("dial tcp 10.0.0.5:5432: connection refused")}
	res, err := newClient(newServer(t, down)).GetStatus(context.Background(), connect.NewRequest(&commonv1.GetStatusRequest{}))
	if err != nil {
		t.Fatalf("GetStatus returned error %v; want ready=false", err)
	}
	if res.Msg.GetData().GetReady() {
		t.Fatal("ready=true while the dependency is down")
	}
}
