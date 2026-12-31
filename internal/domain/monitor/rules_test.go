package monitor

import (
	"reflect"
	"strings"
	"testing"
)

func TestRules(t *testing.T) {
	rules, err := ParseRules(`
# network errors share one issue per host
type:NetworkError message:*timeout* -> network-timeout, {{default}}
type:Http?Error -> http
module:com.example.* +app
file:*/vendor/* -app
`)
	if err != nil {
		t.Fatal(err)
	}
	e := &Error{Exceptions: []Exception{{Type: "NetworkError", Message: "read timeout after 30s", Language: "jvm", Frames: []Frame{
		{Module: "com.example.Cart", Function: "pay"}, {Module: "okhttp3.Call", File: "lib/vendor/Call.kt", InApp: true}, {Module: "com.example.vendor", File: "app/vendor/x.kt"},
	}}}}
	ApplyRules(rules, e)
	if !reflect.DeepEqual(e.Fingerprint, []string{"network-timeout", "{{default}}"}) {
		t.Fatalf("fingerprint = %v", e.Fingerprint)
	}
	if f := e.Exceptions[0].Frames; !f[0].InApp || f[1].InApp || f[2].InApp {
		t.Fatalf("in-app marks = %v (later rules win)", f)
	}
	e = &Error{Exceptions: []Exception{{Type: "HttpXError"}}, Fingerprint: []string{"mine"}}
	ApplyRules(rules, e)
	if e.Fingerprint[0] != "mine" {
		t.Fatal("a fingerprint the app sent was replaced")
	}
	e = &Error{Exceptions: []Exception{{Type: "HttpXError"}}}
	if ApplyRules(rules, e); e.Fingerprint[0] != "http" {
		t.Fatalf("? glob = %v", e.Fingerprint)
	}
	e = &Error{Exceptions: []Exception{{Type: "networkerror", Message: "timeout"}}}
	if ApplyRules(rules, e); e.Fingerprint != nil {
		t.Fatal("matching ignored case")
	}
}

func TestParseRulesRefuses(t *testing.T) {
	for in, want := range map[string]string{
		"type:X":                             "line 1: a frame rule ends with +app",
		"\nmodule:x -> fp":                   "line 2: a fingerprint rule matches type or message",
		"type:X +app":                        "a frame rule matches module, function or file",
		"type:X ->":                          "1 to 8",
		"+app":                               "at least one matcher",
		"type -> x":                          "is not key:glob",
		strings.Repeat("#", MaxRulesBytes+1): "at most 8192 bytes",
	} {
		if _, err := ParseRules(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}
