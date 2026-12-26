package staffroles

import (
	"errors"
	"fmt"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// checkPage checks a list page after its token was parsed (cursorErr): the
// page size (default 50, at most max) and the search's LIKE pattern.
func checkPage(p paging.Request, max int32, cursorErr error) (int32, string, error) {
	search, err := paging.Pattern(p.Search)
	if err = errors.Join(cursorErr, err); err != nil {
		return 0, "", fmt.Errorf("%w: %v", ErrInvalidArgument, paging.ErrInvalid)
	}
	return paging.Size(p.Size, 50, max), search, nil
}
