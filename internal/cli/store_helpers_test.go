package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	storePkg   = "com.example.shop"
	storeAppJS = `{"id":"` + appID + `","name":"Shop","slug":"shop","framework":"flutter","createTime":"2026-12-24T00:00:00Z","platforms":{"android":"` + storePkg + `","ios":"` + storePkg + `"}}`
	storeBase  = "/v1/apps/" + appID + "/store"
	allowed    = `{"decision":"allowed"}`
)

// storeRoutes answers the app lookup, reports and release list.
func storeRoutes() map[string]stubReply {
	return map[string]stubReply{
		"GET /v1/apps/" + appID:           {200, storeAppJS},
		"POST " + storeBase + "/releases": {201, `{"id":"` + uuid.NewString() + `","platform":"android","version":"1","build":"1","track":"internal","status":"completed","source":"cli","createTime":"2026-12-26T00:00:00Z","updateTime":"2026-12-26T00:00:00Z"}`},
		"GET " + storeBase + "/releases":  {200, `{"releases":[]}`},
	}
}

// storeAction is an approval request as the API returns it, for the action
// fields given (merged into a canonical request for this app).
func storeAction(t *testing.T, id, state string, fields map[string]any) string {
	t.Helper()
	canon := map[string]any{"version": 1, "orgId": uuid.NewString(), "appId": appID, "requestedBy": uuid.NewString(), "requestedAt": "2026-12-26T00:00:00Z"}
	for k, v := range fields {
		canon[k] = v
	}
	b, _ := json.Marshal(canon)
	sum := sha256.Sum256(b)
	out, _ := json.Marshal(map[string]any{"id": id, "action": fields, "approvalDigest": hex.EncodeToString(sum[:]), "approvalRequired": true,
		"canonicalRequest": string(b), "createTime": "2026-12-26T00:00:00Z", "expireTime": "2027-01-02T00:00:00Z", "production": true,
		"requestedBy": "api_token", "runner": "cli", "state": state})
	return string(out)
}

// writeTemp writes b to a new file named name and returns its path.
func writeTemp(t *testing.T, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// requestsTo lists the bodies sent to "METHOD path".
func (s *stubAPI) requestsTo(route string) []stubRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []stubRequest
	for _, r := range s.requests {
		if r.Method+" "+r.Path == route {
			out = append(out, r)
		}
	}
	return out
}

// noKeyLeaked fails if any output or API request carries the private key
// (a PEM block) or a piece of its body.
func noKeyLeaked(t *testing.T, e testEnv, api *stubAPI, pem string) {
	t.Helper()
	body := strings.SplitN(pem, "\n", 3)[1][:20]
	all := e.out.String() + e.errOut.String()
	for _, r := range api.requests {
		all += r.Raw + r.Auth
	}
	if strings.Contains(all, "PRIVATE KEY") || strings.Contains(all, body) {
		t.Fatal("the store key reached the output or the API")
	}
}

// setRoute changes one stub answer between commands.
func (s *stubAPI) setRoute(route string, r stubReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[route] = r
}
