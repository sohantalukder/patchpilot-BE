package status

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	commonv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/common/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/common/v1/commonv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

func TestGRPCProtocolIsRefused(t *testing.T) {
	srv := newServer(t, stubPinger{})
	_, err := newClient(srv, connect.WithGRPC()).GetStatus(context.Background(), connect.NewRequest(&commonv1.GetStatusRequest{}))
	if err == nil {
		t.Fatal("gRPC protocol request succeeded; only Connect is allowed")
	}
}

func TestRequestWithoutConnectProtocolHeaderIsRefused(t *testing.T) {
	srv := newServer(t, stubPinger{})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+commonv1connect.StatusServiceGetStatusProcedure, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == http.StatusOK {
		t.Fatal("request without Connect-Protocol-Version was accepted")
	}
}

func TestOversizeMessageIsRefused(t *testing.T) {
	srv := newServer(t, stubPinger{})
	body := `{"pad":"` + strings.Repeat("x", httpx.DefaultBodyLimit) + `"}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL+commonv1connect.StatusServiceGetStatusProcedure, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize message = %d, want 413", res.StatusCode)
	}
}

func TestGetMethodIsRefused(t *testing.T) {
	srv := newServer(t, stubPinger{})
	res, err := srv.Client().Get(srv.URL + commonv1connect.StatusServiceGetStatusProcedure)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %d, want 405", res.StatusCode)
	}
}
