package notify

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestLogRecordsTheEmail(t *testing.T) {
	var buf bytes.Buffer
	_ = Log{Logger: slog.New(slog.NewTextHandler(&buf, nil))}.Send(context.Background(), Email{To: Support, Subject: "New ticket #3", Body: "Open the console"})
	for _, want := range []string{"email not sent", "email_to=support", `email_subject="New ticket #3"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log %q lacks %q", buf.String(), want)
		}
	}
}
