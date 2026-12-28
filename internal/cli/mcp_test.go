package cli

import (
	"bufio"
	"io"
	"strings"
	"testing"
)

func TestMCPServesOverStdioWithTheTokensTools(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{
		"GET /v1/token": {200, `{"tokenId":"6f0c1a7e-1111-4a3b-9c1d-000000000001","organizationId":"6f0c1a7e-3333-4a3b-9c1d-000000000003","scopes":["apps:read"]}`},
	})
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e := newTestEnv(t, "", map[string]string{envAPIURL: api.URL, envToken: testToken})
	e.Stdin, e.Stdout = inR, outW
	done := make(chan int)
	go func() { done <- e.run("mcp") }()
	go func() {
		_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`)
	}()
	lines := bufio.NewScanner(outR)
	lines.Buffer(nil, 1<<20)
	var list string
	for list == "" && lines.Scan() {
		if strings.Contains(lines.Text(), `"id":2`) {
			list = lines.Text()
		}
	}
	_ = inW.Close()
	go func() { _, _ = io.Copy(io.Discard, outR) }()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	if !strings.Contains(list, `"name":"list_deployments"`) || strings.Contains(list, `"name":"request_deployment"`) {
		t.Fatalf("tools/list answer:\n%s", list)
	}
	if r := api.requests[0]; r.Path != "/v1/token" || r.Auth != "Bearer "+testToken || r.UserAgent != "patchpilot-cli/"+Version+" (mcp)" {
		t.Fatalf("request %+v", r)
	}
}

func TestMCPRefusedTokenStopsBeforeServing(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{"GET /v1/token": {401, `{"code":"unauthenticated"}`}})
	e := newTestEnv(t, "", map[string]string{envAPIURL: api.URL, envToken: testToken})
	if code := e.run("mcp"); code != 1 || e.out.Len() != 0 || !strings.Contains(e.errOut.String(), "refused") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, e.out, e.errOut)
	}
}
