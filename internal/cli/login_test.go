package cli

import (
	"os"
	"strings"
	"testing"
)

const tokenInfo = `{"tokenId":"0193d5a5-0000-7000-8000-000000000001","organizationId":"0193d5a5-0000-7000-8000-000000000002","scopes":["apps:read","releases:write"]}`

func TestLoginChecksTheTokenAndSavesItPrivately(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{"GET /v1/token": {200, tokenInfo}})
	e := newTestEnv(t, testToken+"\n", nil)
	if code := e.run("login", "--api-url", api.URL, "--token-stdin"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	if api.requests[0].Auth != "Bearer "+testToken {
		t.Fatalf("Authorization = %q", api.requests[0].Auth)
	}
	if strings.Contains(e.out.String()+e.errOut.String(), testToken) {
		t.Fatal("the full token must never be printed")
	}
	if !strings.Contains(e.out.String(), "ppat_TESTPREF…") {
		t.Fatalf("output should show the masked token: %s", e.out)
	}
	info, err := os.Stat(configPath(e.Env))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, %v; want 0600", info, err)
	}
	dir, _ := os.Stat(e.ConfigDir)
	if dir.Mode().Perm() != 0o700 {
		t.Fatalf("config dir mode = %v; want 0700", dir.Mode().Perm())
	}
	cfg, err := loadConfig(e.Env)
	if err != nil || cfg.Token != testToken || cfg.APIURL != api.URL {
		t.Fatalf("saved config = %+v, %v", cfg, err)
	}
}

func TestLoginDoesNotSaveARefusedToken(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{"GET /v1/token": {401, `{"type":"about:blank","title":"Unauthorized","status":401,"code":"unauthenticated"}`}})
	e := newTestEnv(t, testToken+"\n", nil)
	if code := e.run("login", "--api-url", api.URL, "--token-stdin"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if _, err := os.Stat(configPath(e.Env)); !os.IsNotExist(err) {
		t.Fatal("a refused token must not be saved")
	}
}

func TestLoginRefusesPlainHTTPToARemoteHostBeforeSendingTheToken(t *testing.T) {
	e := newTestEnv(t, testToken+"\n", nil)
	if code := e.run("login", "--api-url", "http://api.example.com", "--token-stdin"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(e.errOut.String(), "https") {
		t.Fatalf("stderr = %s", e.errOut)
	}
}

func TestLoginRejectsSomethingThatIsNotAToken(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{})
	e := newTestEnv(t, "hunter2\n", nil)
	if code := e.run("login", "--api-url", api.URL, "--token-stdin"); code != 1 || len(api.requests) != 0 {
		t.Fatalf("exit %d, requests %d; want 1 and no request", code, len(api.requests))
	}
}

func TestEnvironmentOverridesTheConfigFile(t *testing.T) {
	e := newTestEnv(t, "", map[string]string{envToken: testToken, envAPIURL: "https://api.example.com"})
	cfg, err := credentials(e.Env)
	if err != nil || cfg.Token != testToken || cfg.APIURL != "https://api.example.com" {
		t.Fatalf("credentials = %+v, %v", cfg, err)
	}
	e = newTestEnv(t, "", nil)
	if _, err := credentials(e.Env); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("missing credentials should explain how to log in, got %v", err)
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	e := newTestEnv(t, "", nil)
	for _, args := range [][]string{{"frobnicate"}, {"login"}, {"release"}, {"release", "register", "--platform", "android"}, {"init"}, {"status", "extra"}} {
		if code := e.run(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if code := e.run("version"); code != 0 || !strings.Contains(e.out.String(), "0.89.x") {
		t.Fatalf("version: %d %s", code, e.out)
	}
}
