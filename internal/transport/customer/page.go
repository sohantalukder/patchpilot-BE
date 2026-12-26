package customer

import "github.com/sohantalukder/patchpilot/internal/platform/paging"

// pagedRequest is any list request with paging and search.
type pagedRequest interface {
	GetPageSize() int32
	GetPageToken() string
	GetSearch() string
}

// pageOf is a list request's page.
func pageOf(m pagedRequest) paging.Request {
	return paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken(), Search: m.GetSearch()}
}
