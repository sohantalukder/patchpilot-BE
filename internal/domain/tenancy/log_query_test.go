package tenancy

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseLogQuery(t *testing.T) {
	for query, want := range map[string][]queryTerm{
		"": nil,
		"level:error !logger:net release:4.2.0 user.tier:gold": {
			{"severity", "error", false}, {"logger", "net", true}, {"app_version", "4.2.0", false}, {"attr:user.tier", "gold", false}},
		`installation:00AB00AB00AB00AB session:0194A000-0000-7000-8000-000000000001 "50%" timed out`: {
			{"installation", "00ab00ab00ab00ab", false}, {"session", "0194a000-0000-7000-8000-000000000001", false}, {"text", `%50\%%`, false}, {"text", "%timed out%", false}},
		`!"cache hit" device:"Pixel 8" screen:/cart`: {{"text", "%cache hit%", true}, {"device", "Pixel 8", false}, {"screen", "/cart", false}},
	} {
		got, err := parseLogQuery(query)
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q = %+v, want %+v", query, got, want)
		}
	}
}

func TestParseLogQueryRefuses(t *testing.T) {
	for query, want := range map[string]string{
		"severity:fatal":         "in severity:fatal, use debug",
		"platform:web":           "use android or ios",
		"session:abc":            "use a session ID",
		"installation:00ab":      "16-character short ID",
		"logger:":                "add a value",
		`"open`:                  "quote is not closed",
		strings.Repeat("a ", 21): "at most 20 terms",
	} {
		_, err := parseLogQuery(query)
		if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", query, err, want)
		}
	}
}
