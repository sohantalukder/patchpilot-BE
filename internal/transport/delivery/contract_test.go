package delivery

import (
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/contracttest"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

func TestContract(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	contracttest.Check(t, spec, func(r chi.Router, h httpx.Health) { HandlerFromMux(h, r) })
}
