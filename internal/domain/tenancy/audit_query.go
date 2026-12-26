package tenancy

// AuditPage is a page of events, newest first, and the token for the next one ("" at the end).
type AuditPage struct {
	Events        []AuditEvent
	NextPageToken string
}
