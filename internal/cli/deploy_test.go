package cli

import (
	"encoding/base64"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

func TestBasisPoints(t *testing.T) {
	for in, want := range map[string]int{"5": 500, "0.5": 50, "0.01": 1, "100": 10000, "12.34": 1234} {
		if got, err := basisPoints(in); err != nil || got != want {
			t.Errorf("basisPoints(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "0", "0.001", "100.01", "-1", "abc", "12.345"} {
		if _, err := basisPoints(bad); err == nil {
			t.Errorf("basisPoints(%q) accepted", bad)
		}
	}
}

// deploymentWith returns a stub GET deployment answer whose prepared step carries payload.
func deploymentWith(depID, updateID, channel string, maxBP int, step string) string {
	return `{"id":"` + depID + `","platform":"android","runtimeId":"` + uuid.NewString() + `","channel":"` + channel + `","updateId":"` + updateID +
		`","state":"approved","maxBasisPoints":` + itoa(maxBP) + `,"currentBasisPoints":0,"latestGeneration":0,"approvalRequired":false,` +
		`"requestedBy":"api_token","createTime":"2027-01-01T00:00:00Z","steps":[` + step + `]}`
}

func itoa(n int) string { return strconv.Itoa(n) }

func stepJSONFor(id string, gen int64, bp int, payload []byte) string {
	return `{"id":"` + id + `","generation":` + itoa(int(gen)) + `,"action":"activate","basisPoints":` + itoa(bp) + `,"status":"prepared","payload":"` +
		base64.StdEncoding.EncodeToString(payload) + `","payloadSha256":"` + strings.Repeat("a", 64) + `","expireTime":"2027-04-01T00:00:00Z","createTime":"2027-01-01T00:00:00Z"}`
}

func deploymentDoc(t *testing.T, depID, app, updateID, channel string, bp int) []byte {
	t.Helper()
	b, err := signing.BuildDeployment(signing.Deployment{DeploymentVersion: 1, DeploymentID: depID, AppID: app, Platform: "android",
		RuntimeID: uuid.NewString(), Channel: channel, Generation: 3, Action: signing.ActionActivate, UpdateID: updateID,
		ContentDigest: strings.Repeat("c", 64), RolloutBasisPoints: bp, RolloutSeed: "seed-for-cli-tests-01", NotBefore: "2027-01-01T00:00:00Z",
		ExpiresAt: "2027-04-01T00:00:00Z", PolicyVersion: 1, ApprovalDigest: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeploySignChecksTheDocumentAndSendsOnlyAnEnvelope(t *testing.T) {
	depID, updateID, stepID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	base := "/v1/apps/" + appID + "/deployments/" + depID
	cases := []struct {
		name, want string
		doc        []byte
		bp         int // the step's rollout, as the API describes it
	}{
		{"matching document", "", deploymentDoc(t, depID, appID, updateID, "production", 500), 500},
		{"another app", "another deployment", deploymentDoc(t, depID, uuid.NewString(), updateID, "production", 500), 500},
		{"another update", "another deployment", deploymentDoc(t, depID, appID, uuid.NewString(), "production", 500), 500},
		{"another channel", "another deployment", deploymentDoc(t, depID, appID, updateID, "staging", 500), 500},
		{"above the approved maximum", "approved maximum", deploymentDoc(t, depID, appID, updateID, "production", 5000), 5000},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			api := newStubAPI(t, map[string]stubReply{
				"GET " + base: {200, deploymentWith(depID, updateID, "production", 2500, stepJSONFor(stepID, 3, tt.bp, tt.doc))},
				"POST " + base + "/steps/" + stepID + "/signature": {200, `{"id":"` + stepID + `","generation":3,"action":"activate","basisPoints":500,"status":"published",` +
					`"payloadSha256":"` + strings.Repeat("a", 64) + `","expireTime":"2027-04-01T00:00:00Z","createTime":"2027-01-01T00:00:00Z"}`},
			})
			e := loggedIn(t, api)
			_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})
			key := filepath.Join(t.TempDir(), "deploy.pem")
			run(t, e, "keys", "generate", "--out", key)
			code := run(t, e, "deploy", "sign", depID, "--key", key)
			var posted string
			for _, r := range api.requests {
				if strings.Contains(r.Raw, "PRIVATE KEY") {
					t.Fatal("a request carried a private key")
				}
				if r.Method == "POST" {
					posted = r.Raw
				}
			}
			if tt.want != "" {
				if code != 1 || !strings.Contains(e.errOut.String(), tt.want) || posted != "" {
					t.Fatalf("exit %d, %q, posted %v; want refusal %q before any signature", code, e.errOut, posted != "", tt.want)
				}
				return
			}
			if code != 0 {
				t.Fatalf("exit %d: %s", code, e.errOut)
			}
			env, err := signing.ParseEnvelope([]byte(posted), signing.MaxDeploymentEnvelope)
			if err != nil || env.PayloadType != signing.DeploymentType {
				t.Fatalf("posted body is not a deployment envelope: %v", err)
			}
			if got, _ := env.PayloadBytes(); string(got) != string(tt.doc) {
				t.Fatal("the envelope does not carry the prepared bytes")
			}
		})
	}
}
