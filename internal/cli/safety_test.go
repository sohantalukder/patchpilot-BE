package cli

import "testing"

func TestCheckAPIURL(t *testing.T) {
	for _, ok := range []string{"https://api.example.com", "https://api.example.com/", "http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		if err := checkAPIURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://api.example.com", "http://192.168.0.10:8080", "ftp://x", "api.example.com", "https://user:pw@api.example.com",
		"https://api.example.com/v1", "https://api.example.com?x=1", ""} {
		if err := checkAPIURL(bad); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestMaskShowsOnlyThePublicPrefix(t *testing.T) {
	token := "ppat_AbCdEfGh" + "SECRETSECRETSECRETSECRETSECRETSECRETS"
	if got := mask(token); got != "ppat_AbCdEfGh…" {
		t.Fatalf("mask = %q", got)
	}
	if got := mask("short"); got != "ppat_…" {
		t.Fatalf("mask(short) = %q", got)
	}
}
