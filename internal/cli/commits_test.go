package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMonitorCommitsReadsGitSinceTheLastTag(t *testing.T) {
	api, e, _, _ := symbolsEnv(t, map[string]stubReply{}, testMap)
	api.routes["PUT /v1/apps/"+appID+"/commits"] = stubReply{200, `{"commits":2}`}
	dir := e.WorkDir
	gitIn := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Dana Lee", "-c", "user.email=dana@acme.example", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(file, msg string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(msg), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn("add", file)
		gitIn("commit", "-q", "-m", msg)
	}
	gitIn("init", "-q")
	commit("lib/main.dart", "First")
	gitIn("tag", "v4.1.0")
	commit("lib/checkout/service.dart", "Retry submit")
	commit("lib/cart/page.dart", "Move pay button")
	if code := run(t, e, "monitor", "commits", "--platform", "android", "--app-version", "4.2.0", "--app-build", "412"); code != 0 {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
	body := api.requests[len(api.requests)-1].Body
	commits := body["commits"].([]any)
	if body["appBuild"] != "412" || len(commits) != 2 {
		t.Fatalf("body = %v", body)
	}
	newest := commits[0].(map[string]any)
	if newest["subject"] != "Move pay button" || newest["author"] != "Dana Lee" || newest["files"].([]any)[0] != "lib/cart/page.dart" || len(newest["sha"].(string)) != 40 {
		t.Fatalf("newest commit = %v", newest)
	}
	for _, c := range commits {
		for k := range c.(map[string]any) {
			if k == "email" {
				t.Fatal("an email was sent")
			}
		}
	}
}

func TestParseGitLog(t *testing.T) {
	out := "\x1e" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\x1fDana\x1f2027-01-01T10:00:00+06:00\x1fFix it\n\nlib/a.dart\nlib/b.dart\n"
	got, err := parseGitLog(out)
	if err != nil || len(got) != 1 || len(got[0].Files) != 2 || got[0].Time.UTC().Hour() != 4 {
		t.Fatalf("commits = %+v, %v", got, err)
	}
	if _, err := parseGitLog("\x1ebroken"); err == nil {
		t.Error("a broken line parsed")
	}
}
