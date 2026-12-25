package rpcx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	commonv1 "github.com/sohantalukder/patchpilot/internal/gen/common/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/common/v1/commonv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// statusStub answers GetStatus with whatever fail returns.
type statusStub struct{ fail error }

func (s statusStub) GetStatus(context.Context, *connect.Request[commonv1.GetStatusRequest]) (*connect.Response[commonv1.GetStatusResponse], error) {
	if s.fail != nil {
		return nil, s.fail
	}
	return connect.NewResponse(&commonv1.GetStatusResponse{Data: &commonv1.GetStatusData{Ready: true}}), nil
}

func serve(t *testing.T, s statusStub) (*httptest.Server, commonv1connect.StatusClient) {
	t.Helper()
	r := httpx.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	path, h := commonv1connect.NewStatusHandler(s, HandlerOptions()...)
	Mount(r, path, h)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, commonv1connect.NewStatusClient(srv.Client(), srv.URL, connect.WithProtoJSON())
}

func TestResponsesCarryDataAndMeta(t *testing.T) {
	srv, _ := serve(t, statusStub{})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+commonv1connect.StatusGetStatusProcedure, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Data map[string]any `json:"data"`
		Meta struct {
			RequestID string `json:"requestId"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.StatusCode != 200 {
		t.Fatalf("status %d, decode %v", res.StatusCode, err)
	}
	if body.Data["ready"] != true || body.Meta.RequestID == "" || body.Meta.RequestID != res.Header.Get("X-Request-Id") {
		t.Fatalf("body = %+v, X-Request-Id %q; want data.ready and meta.requestId matching the header", body, res.Header.Get("X-Request-Id"))
	}
}

func TestErrorsCarryAProblem(t *testing.T) {
	_, c := serve(t, statusStub{fail: connect.NewError(connect.CodeNotFound, errors.New("app not found"))})
	_, err := c.GetStatus(context.Background(), connect.NewRequest(&commonv1.GetStatusRequest{}))
	ce := new(connect.Error)
	if !errors.As(err, &ce) || ce.Code() != connect.CodeNotFound {
		t.Fatalf("err = %v, want not_found", err)
	}
	p := problemOf(t, ce)
	if p.GetStatus() != 404 || p.GetTitle() != "Not Found" || p.GetCode() != "not_found" || p.GetDetail() != "app not found" || p.GetRequestId() == "" {
		t.Fatalf("problem = %v", p)
	}
}

func TestInternalErrorsHideTheirText(t *testing.T) {
	_, c := serve(t, statusStub{fail: errors.New("pq: password authentication failed for user pp_owner")})
	_, err := c.GetStatus(context.Background(), connect.NewRequest(&commonv1.GetStatusRequest{}))
	ce := new(connect.Error)
	if !errors.As(err, &ce) || ce.Code() != connect.CodeInternal || strings.Contains(ce.Message(), "pq:") {
		t.Fatalf("err = %v, want internal without the cause", err)
	}
	if p := problemOf(t, ce); p.GetStatus() != 500 || strings.Contains(p.GetDetail(), "pq:") {
		t.Fatalf("problem = %v", p)
	}
}

func TestUnknownMethodIsAProblem404(t *testing.T) {
	srv, _ := serve(t, statusStub{})
	res, err := srv.Client().Post(srv.URL+"/common.v1.Status/Nope", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 404 || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("unknown method = %d %s, want a 404 problem", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func problemOf(t *testing.T, ce *connect.Error) *commonv1.Problem {
	t.Helper()
	for _, d := range ce.Details() {
		v, err := d.Value()
		if p, ok := v.(*commonv1.Problem); ok && err == nil {
			return p
		}
	}
	t.Fatalf("error %v has no Problem detail", ce)
	return nil
}
