package monitor

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

func TestScrubRules(t *testing.T) {
	r, err := ParseScrubRules("# ours\ntext: order-????\ntext: Card *end\n\nkey: email\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Text("paid order-1234 with card 4111 end now"); got != "paid [filtered] with [filtered] now" {
		t.Errorf("text = %q", got)
	}
	tail, _ := ParseScrubRules("text: secret-*")
	if got := tail.Text("key secret-abc1 sent"); got != "key [filtered] sent" {
		t.Errorf("a trailing * = %q", got)
	}
	handled := true
	e := &Error{Exceptions: []Exception{{Type: "X", Message: "order-9876 failed"}}, Handled: &handled,
		Tags: map[string]string{"email": "a@b", "plan": "order-0001"}, Extra: map[string]jsontext.Value{"email": jsontext.Value(`"x"`), "note": jsontext.Value(`"order-5555"`)},
		Steps: []jsontext.Value{jsontext.Value(`{"type":"log","time":1,"body":"order-1111 sent"}`)}}
	r.Error(e)
	if e.Exceptions[0].Message != "[filtered] failed" || e.Tags["email"] != "" || e.Tags["plan"] != "[filtered]" || e.Extra["email"] != nil ||
		string(e.Extra["note"]) != `"[filtered]"` || !strings.Contains(string(e.Steps[0]), `"body":"[filtered] sent"`) {
		t.Errorf("error = %+v, steps %s", e, e.Steps[0])
	}
	l := &Log{Body: "order-2222", Attributes: map[string]any{"email": "a@b", "n": 3.0}}
	r.Log(l)
	if l.Body != "[filtered]" || l.Attributes["email"] != nil || l.Attributes["n"] != 3.0 {
		t.Errorf("log = %+v", l)
	}
	for _, bad := range []string{"txt: x", "text:", "text: **", "key:", strings.Repeat("text: a\n", 51), strings.Repeat("a", MaxScrubText+1)} {
		if _, err := ParseScrubRules(bad); err == nil {
			t.Errorf("%q parsed", bad[:min(len(bad), 20)])
		}
	}
	if empty, _ := ParseScrubRules(""); !empty.Empty() {
		t.Error("no rules aren't empty")
	}
}
