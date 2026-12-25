package customer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
)

func TestUnavailableBillingHidesTheProvider(t *testing.T) {
	var logged bytes.Buffer
	cause := fmt.Errorf("%w: Paddle has no default payment link set", billing.ErrUnavailable)
	err := rpcError(context.Background(), slog.New(slog.NewTextHandler(&logged, nil)), cause)
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeUnavailable || ce.Message() != billing.ErrUnavailable.Error() {
		t.Fatalf("rpcError = %v, want unavailable with the plain message", err)
	}
	if !strings.Contains(logged.String(), "default payment link") {
		t.Errorf("the cause wasn't logged for operators: %q", logged.String())
	}
}
