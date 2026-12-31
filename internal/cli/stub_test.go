package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// The token tests use: 48 characters like a real one.
const testToken = "ppat_TESTPREF" + "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"

// stubAPI is a fake customer API that records requests and answers from routes.
type stubAPI struct {
	*httptest.Server
	mu       sync.Mutex
	requests []stubRequest
	routes   map[string]stubReply // "METHOD /path"
}

type stubRequest struct {
	Method, Path, Auth string
	UserAgent          string
	Header             http.Header
	Body               map[string]any
	Raw                string
}

type stubReply struct {
	status int
	body   string
}

func newStubAPI(t *testing.T, routes map[string]stubReply) *stubAPI {
	t.Helper()
	s := &stubAPI{routes: routes}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		req := stubRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), UserAgent: r.UserAgent(), Header: r.Header, Raw: string(raw)}
		_ = json.Unmarshal(raw, &req.Body)
		s.mu.Lock()
		s.requests = append(s.requests, req)
		reply, ok := s.routes[r.Method+" "+r.URL.Path]
		s.mu.Unlock()
		if !ok {
			reply = stubReply{404, `{"type":"about:blank","title":"Not Found","status":404,"code":"not_found"}`}
		}
		body := reply.body
		if reply.status >= 200 && reply.status < 300 && body != "" {
			body = `{"data":` + body + `,"meta":{"requestId":"stub"}}` // the response model (ADR-0018)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	return s
}

// testEnv is an Env with temporary config and project directories and captured output.
type testEnv struct {
	Env
	out, errOut *bytes.Buffer
}

func newTestEnv(t *testing.T, stdin string, vars map[string]string) testEnv {
	t.Helper()
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	return testEnv{
		Env: Env{
			Stdin: strings.NewReader(stdin), Stdout: out, Stderr: errOut,
			Getenv:    func(k string) string { return vars[k] },
			ConfigDir: filepath.Join(t.TempDir(), "patchpilot"), WorkDir: t.TempDir(), HTTP: http.DefaultClient,
		},
		out: out, errOut: errOut,
	}
}

func (e testEnv) run(args ...string) int { return Run(context.Background(), args, e.Env) }

// writeProject puts a minimal bare React Native 0.89 project in dir.
func writeProject(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json":                           `{"dependencies":{"react-native":"0.89.1"}}`,
		"node_modules/react-native/package.json": `{"version":"0.89.1"}`,
		"node_modules/react-native/node_modules/hermes-compiler/package.json": `{"version":"260318099.0.9"}`,
		"android/app/build.gradle":                 "android {}",
		"android/app/src/main/AndroidManifest.xml": "<manifest/>",
		"ios/Podfile.lock":                         "PODS:\n",
		"ios/App/AppDelegate.swift":                "class AppDelegate {}",
	}
	for rel, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func mustUUID(s string) uuid.UUID { return uuid.MustParse(s) }
