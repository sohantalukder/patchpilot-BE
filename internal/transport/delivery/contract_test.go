package delivery

import (
	"testing"

	"github.com/sohantalukder/patchpilot/internal/contracttest"
)

func TestContract(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	contracttest.Check(t, spec, Mount, nil)
}
