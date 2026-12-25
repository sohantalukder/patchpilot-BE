package delivery

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidEvent(t *testing.T) {
	id, upd := uuid.New(), uuid.New()
	cases := []struct {
		name string
		e    Event
		want bool
	}{
		{"session on embedded", Event{ID: id, Type: "session_start"}, true},
		{"session on update", Event{ID: id, Type: "session_start", UpdateID: upd}, true},
		{"download", Event{ID: id, Type: "update_downloaded", UpdateID: upd}, true},
		{"failed download with code", Event{ID: id, Type: "update_download_failed", UpdateID: upd, Error: "digest"}, true},
		{"rollback with code", Event{ID: id, Type: "update_rolled_back", UpdateID: upd, Error: "files_changed"}, true},
		{"unknown type", Event{ID: id, Type: "purchase", UpdateID: upd}, false},
		{"no event id", Event{Type: "session_start"}, false},
		{"update event without update", Event{ID: id, Type: "update_healthy"}, false},
		{"failure without code", Event{ID: id, Type: "update_download_failed", UpdateID: upd}, false},
		{"code from another type", Event{ID: id, Type: "update_rolled_back", UpdateID: upd, Error: "digest"}, false},
		{"code on a type without codes", Event{ID: id, Type: "update_healthy", UpdateID: upd, Error: "unhealthy"}, false},
		{"free text as code", Event{ID: id, Type: "update_download_failed", UpdateID: upd, Error: "user@example.com"}, false},
	}
	for _, c := range cases {
		if got := ValidEvent(c.e); got != c.want {
			t.Errorf("%s: ValidEvent = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEventTime(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		in     time.Time
		want   time.Time
		wantOK bool
	}{
		{"past", now.Add(-time.Hour), now.Add(-time.Hour), true},
		{"future clamps to now", now.Add(time.Hour), now, true},
		{"exactly the oldest kept", now.Add(-MaxEventAge), now.Add(-MaxEventAge), true},
		{"older than a week dropped", now.Add(-MaxEventAge - time.Second), now.Add(-MaxEventAge - time.Second), false},
	}
	for _, c := range cases {
		got, ok := eventTime(c.in, now)
		if !got.Equal(c.want) || ok != c.wantOK {
			t.Errorf("%s: eventTime = %v %v, want %v %v", c.name, got, ok, c.want, c.wantOK)
		}
	}
}
