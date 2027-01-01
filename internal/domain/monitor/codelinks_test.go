package monitor

import (
	"strings"
	"testing"
	"time"
)

func TestParseCodeMappings(t *testing.T) {
	m, err := ParseCodeMappings("# ours\nlib/ => https://github.com/acme/shop/ main\ncom/acme/ => https://gitlab.com/acme/android main app/src/main/java/com/acme/\n")
	if err != nil || len(m) != 2 || m[0].Repo != "https://github.com/acme/shop" || m[0].Path != "lib/" || m[1].Path != "app/src/main/java/com/acme/" {
		t.Fatalf("mappings = %+v, %v", m, err)
	}
	if p, ok := RepoPath(m, "com/acme/Cart.kt"); !ok || p != "app/src/main/java/com/acme/Cart.kt" {
		t.Errorf("repo path = %q %v", p, ok)
	}
	for _, bad := range []string{"lib/ https://github.com/a/b main", "lib/ => http://github.com/a/b main", "lib/ => https://github.com/a/b", "=> https://x.example main"} {
		if _, err := ParseCodeMappings(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestOwnership(t *testing.T) {
	r, err := ParseOwnership("path:lib/checkout/** Dana@acme.example\ntype:Socket* sam@acme.example\npath:lib/*.dart lee@acme.example\n")
	if err != nil || len(r) != 3 || r[0].Email != "dana@acme.example" {
		t.Fatalf("rules = %+v, %v", r, err)
	}
	for _, c := range []struct {
		file, typ string
		want      int
	}{
		{"lib/checkout/pay/service.dart", "StateError", 0},
		{"lib/checkout/service.dart", "SocketException", 1},
		{"lib/main.dart", "StateError", 2},
		{"lib/cart/page.dart", "StateError", -1},
		{"package:shop/checkout/service.dart", "StateError", 0},
	} {
		if got := Owner(r, c.file, c.typ); got != c.want {
			t.Errorf("Owner(%q, %q) = %d, want %d", c.file, c.typ, got, c.want)
		}
	}
	for _, bad := range []string{"path:lib/** not-an-email", "owner:x a@b.example", "path: a@b.example", "path:x a@b.example extra"} {
		if _, err := ParseOwnership(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestParseTrackers(t *testing.T) {
	tr, err := ParseTrackers("github https://github.com/acme/shop\njira https://acme.atlassian.net 10000 10001")
	if err != nil || len(tr) != 2 || tr[1].ProjectID != "10000" || tr[1].IssueTypeID != "10001" {
		t.Fatalf("trackers = %+v, %v", tr, err)
	}
	for _, bad := range []string{"linear https://linear.app/acme", "jira https://acme.atlassian.net PROJ 1", "github https://github.com/a/b?x=1", strings.Repeat("github https://github.com/a/b\n", 4)} {
		if _, err := ParseTrackers(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestSuspectCommits(t *testing.T) {
	sha := func(c string) string { return strings.Repeat(c, 40) }
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	commits, err := CleanCommits([]Commit{
		{SHA: sha("a"), Author: "Dana", Time: day, Subject: "Retry submit", Files: []string{"lib/checkout/service.dart"}},
		{SHA: sha("b"), Author: "Sam", Time: day.Add(time.Hour), Subject: "Move pay button", Files: []string{"lib/cart/page.dart", "README.md"}},
		{SHA: sha("c"), Author: "Lee", Time: day.Add(2 * time.Hour), Subject: "Docs", Files: []string{"README.md"}},
		{SHA: sha("d"), Author: "Kim", Time: day.Add(3 * time.Hour), Subject: "Tweak submit", Files: []string{"lib/checkout/service.dart"}},
		{SHA: sha("a"), Subject: "duplicate"},
	})
	if err != nil || len(commits) != 4 {
		t.Fatalf("commits = %v, %v", commits, err)
	}
	got := SuspectCommits([]string{"package:shop/checkout/service.dart", "package:shop/cart/page.dart"}, commits, nil)
	if len(got) != 3 || got[0].Commit.SHA != sha("d") || got[1].Commit.SHA != sha("a") || got[2].Commit.SHA != sha("b") || got[2].Frame != 1 {
		t.Fatalf("suspects = %+v", got)
	}
	mapped := SuspectCommits([]string{"com/acme/Cart.kt"}, []Commit{{SHA: sha("e"), Files: []string{"app/src/main/java/com/acme/Cart.kt"}}},
		[]CodeMapping{{Prefix: "com/acme/", Path: "app/src/main/java/com/acme/"}})
	if len(mapped) != 1 {
		t.Errorf("mapped suspects = %+v", mapped)
	}
	if _, err := CleanCommits([]Commit{{SHA: "abc"}}); err == nil {
		t.Error("a short SHA passed")
	}
}
