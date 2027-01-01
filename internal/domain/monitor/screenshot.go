package monitor

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
)

// screenshotQuality is the JPEG quality of a stored screenshot.
const screenshotQuality = 80

// ReencodeScreenshot draws an uploaded screenshot again as a new JPEG, which
// carries none of the upload's metadata or trailing bytes. It refuses
// anything but a JPEG of exactly the declared size, and reads the header
// before decoding, so a small file can't claim a huge image.
func ReencodeScreenshot(raw []byte, width, height int) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("not a readable JPEG")
	}
	if cfg.Width != width || cfg.Height != height || width > MaxScreenshotSide || height > MaxScreenshotSide {
		return nil, fmt.Errorf("the image is %dx%d, not the %dx%d its error declared", cfg.Width, cfg.Height, width, height)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("not a readable JPEG")
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: screenshotQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// AttachmentKey is where the worker keeps a stored screenshot (.jpg) or frames bundle (.frames) in the monitoring bucket.
func AttachmentKey(org, app, id uuid.UUID, kind string) string {
	ext := ".jpg"
	switch kind {
	case KindFrames:
		ext = ".frames"
	case KindFile:
		ext = ".file"
	case KindReplay:
		ext = ".replay"
	}
	return "attachments/" + org.String() + "/" + app.String() + "/" + id.String() + ext
}

// ScreenshotsArgs asks the worker to store uploaded screenshots and delete purged ones.
type ScreenshotsArgs struct{}

// Kind names the job.
func (ScreenshotsArgs) Kind() string { return "monitor_screenshots" }

// InsertOpts puts the job on the monitoring queue.
func (ScreenshotsArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: "monitor"} }
