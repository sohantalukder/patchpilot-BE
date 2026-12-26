package paging

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTokensRoundTrip(t *testing.T) {
	id := uuid.New()
	at := time.Date(2026, 12, 26, 10, 0, 0, 123456000, time.UTC)
	gotT, gotID, ok, err := ParseTimeToken(TimeToken(at, id))
	if err != nil || !ok || !gotT.Equal(at) || gotID != id {
		t.Fatalf("time token: %v %v %v %v", gotT, gotID, ok, err)
	}
	key, gotID, ok, err := ParseTextToken(TextToken("Prime Now ✓", id))
	if err != nil || !ok || key != "Prime Now ✓" || gotID != id {
		t.Fatalf("text token: %q %v %v %v", key, gotID, ok, err)
	}
	if _, _, ok, err := ParseTextToken(""); ok || err != nil {
		t.Fatal("empty token must mean the first page")
	}
}

func TestBadTokensAndSearchesAreRefused(t *testing.T) {
	for _, tok := range []string{"%%%", "c2hvcnQ", TextToken("not-a-time", uuid.New())} {
		if _, _, _, err := ParseTimeToken(tok); !errors.Is(err, ErrInvalid) {
			t.Errorf("token %q: err = %v", tok, err)
		}
	}
	if _, err := Pattern(strings.Repeat("a", MaxSearch+1)); !errors.Is(err, ErrInvalid) {
		t.Error("over-long search accepted")
	}
}

func TestPatternMakesWildcardsLiteral(t *testing.T) {
	for in, want := range map[string]string{"": "", "  ": "", " Ola ": "%Ola%", "50%_off": `%50\%\_off%`, `a\b`: `%a\\b%`} {
		if got, err := Pattern(in); err != nil || got != want {
			t.Errorf("Pattern(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if Size(0, 50, 200) != 50 || Size(500, 50, 200) != 50 || Size(20, 50, 200) != 20 {
		t.Error("Size bounds")
	}
}

func TestKeyTokensRoundTrip(t *testing.T) {
	n, ok, err := ParseIntToken(IntToken(42))
	if err != nil || !ok || n != 42 {
		t.Fatalf("int token: %d %v %v", n, ok, err)
	}
	when := time.Date(2026, 12, 26, 10, 0, 0, 123456000, time.UTC)
	got, key, ok, err := ParseTimeTextToken(TimeTextToken(when, "evt_a b"))
	if err != nil || !ok || !got.Equal(when) || key != "evt_a b" {
		t.Fatalf("time text token: %v %q %v %v", got, key, ok, err)
	}
	if _, _, _, err := ParseTimeTextToken(TextToken("no-time", uuid.Nil)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("time text token without a time: %v", err)
	}
	if _, _, err := ParseIntToken(TextToken("x", uuid.Nil)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("int token that is not a number: %v", err)
	}
}

func TestTrimSetsTheNextToken(t *testing.T) {
	tok := func(n int) string { return strings.Repeat("x", n) }
	if rows, next := Trim([]int{1, 2}, 2, tok); len(rows) != 2 || next != "" {
		t.Fatalf("a full last page: %v %q", rows, next)
	}
	if rows, next := Trim([]int{1, 2, 3}, 2, tok); len(rows) != 2 || next != "xx" {
		t.Fatalf("a page with more after it: %v %q", rows, next)
	}
}
