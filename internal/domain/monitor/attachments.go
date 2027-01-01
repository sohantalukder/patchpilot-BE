package monitor

import (
	"time"

	"github.com/google/uuid"
)

// Screenshot limits (monitor-v1 "Screenshots"): an upload's bytes, and what
// an app's stored screenshots may take over AttachmentWindow.
const (
	MaxAttachmentBody = 1 << 20
	MaxFramesBody     = 2 << 20
	AttachmentCap     = 1 << 30
	AttachmentWindow  = 14 * 24 * time.Hour
)

// Attachment kinds, and the content types their uploads carry.
const (
	KindScreenshot = "screenshot"
	KindFrames     = "frames"
	FramesType     = "application/vnd.patchpilot.frames"
	// KindReplay is a segment of a recorded session (since S10, ADR-0056), uploaded as ReplayType in the frames format.
	KindReplay = "replay"
	ReplayType = "application/vnd.patchpilot.replay"
	// KindFile is a file the app attached to an error (since S6, ADR-0051 §3), uploaded as FileType.
	KindFile = "file"
	FileType = "application/vnd.patchpilot.file"
	// MaxFileBytes is the largest file an app may attach.
	MaxFileBytes = 256 << 10
	// MaxFiles is how many files one error may carry.
	MaxFiles = 3
)

// FileTypes are the content types an app may attach.
var FileTypes = map[string]bool{"text/plain": true, "application/json": true, "image/png": true, "image/jpeg": true}

// FileRef names a file an error carries; its bytes arrive in an attachment slot.
type FileRef struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	ContentType string    `json:"contentType"`
	Size        int       `json:"size"`
}

// ReplayCaps are the bytes of stored replay an app may keep over AttachmentWindow, by plan code (ADR-0056 §3).
var ReplayCaps = map[string]int64{"free": 256 << 20, "starter": 2 << 30, "pro": 10 << 30, "business": 50 << 30}
