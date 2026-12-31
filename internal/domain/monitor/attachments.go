package monitor

import "time"

// Screenshot limits (monitor-v1 "Screenshots"): an upload's bytes, and what
// an app's stored screenshots may take over AttachmentWindow.
const (
	MaxAttachmentBody = 1 << 20
	AttachmentCap     = 1 << 30
	AttachmentWindow  = 14 * 24 * time.Hour
)
