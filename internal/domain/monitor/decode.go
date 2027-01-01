// Package monitor implements monitor-v1 (docs/spec/monitor-v1.md, ADR-0036):
// decoding and judging what a monitor SDK sends, redaction, installation
// tokens, and storing records for ingest-api.
package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Request and record limits from monitor-v1.
const (
	MaxConfigBody  = 4096
	MaxRecordsBody = 262144
	maxRecordBytes = 131072
	maxSessions    = 16
	maxRecords     = 100
	maxRecordAge   = 7 * 24 * time.Hour
	clockTolerance = 5 * time.Minute
)

// Protocols are the monitor-v1 versions this server accepts.
var Protocols = []int{1}

// ErrBatch is a batch-level problem: the device drops the batch (400).
var ErrBatch = errors.New("not a valid monitor-v1 request")

var (
	installationPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
	channelPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
	digestPattern       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	imageIDPattern      = regexp.MustCompile(`^[0-9a-f]{8,64}$`)
	addressPattern      = regexp.MustCompile(`^0x[0-9A-Fa-f]{1,16}$`)
)

var (
	platforms  = map[string]bool{"android": true, "ios": true}
	sdkNames   = map[string]bool{"react-native": true, "flutter": true, "android": true, "ios": true}
	severities = map[string]bool{"debug": true, "info": true, "warning": true, "error": true}
	languages  = map[string]bool{"javascript": true, "dart": true, "jvm": true, "native": true}
	statuses   = map[string]bool{"started": true, "ok": true, "crashed": true, "abnormal": true}
	mechanisms = map[string]bool{"captured": true, "jsGlobal": true, "jsPromise": true, "dartFlutter": true, "dartPlatform": true,
		"dartIsolate": true, "jvmUncaught": true, "kotlinNative": true, "nsException": true, "signal": true, "mach": true,
		"osCrash": true, "osAnr": true, "osHang": true, "watchdog": true, "oom": true, MechanismMessage: true}
	droppedReasons = map[string]bool{"queueFull": true, "tooLarge": true, "beforeSend": true, "consentRefused": true, "expired": true, "rateLimited": true}
)

// strict refuses duplicate member names (json/v2's default) and turns invalid
// UTF-8 into U+FFFD. Unknown members are ignored except where a struct catches
// them in an Extra field, which must stay empty: the request, a record, an
// exception and a frame refuse them; sdk, sessions and code don't.
var strict = jsontext.AllowInvalidUTF8(true)

// SDK names the monitor SDK that sent a request.
type SDK struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Integrations are what the SDK turned on (since U2); DecodeBatch keeps the valid names.
	Integrations []string `json:"integrations,omitzero"`
}

// ConfigRequest is a config call.
type ConfigRequest struct {
	Protocol     int            `json:"protocol"`
	Org          uuid.UUID      `json:"organizationId"`
	App          uuid.UUID      `json:"appId"`
	Platform     string         `json:"platform"`
	Installation string         `json:"installationId"`
	SDK          SDK            `json:"sdk"`
	AppVersion   string         `json:"appVersion"`
	AppBuild     string         `json:"appBuild"`
	OSVersion    string         `json:"osVersion"`
	Token        string         `json:"token"`
	Extra        jsontext.Value `json:",embed"`
}

// DecodeConfig parses a config call. Free-text members are cleaned, never refused.
func DecodeConfig(body []byte) (ConfigRequest, error) {
	var c ConfigRequest
	if json.Unmarshal(body, &c, strict) != nil || c.Protocol < 1 || c.Extra != nil || !target(c.Org, c.App, c.Platform, c.Installation, c.SDK) {
		return ConfigRequest{}, ErrBatch
	}
	c.SDK.Version, c.AppVersion, c.AppBuild, c.OSVersion = clean(c.SDK.Version, 32), clean(c.AppVersion, 64), clean(c.AppBuild, 64), clean(c.OSVersion, 64)
	return c, nil
}

func target(org, app uuid.UUID, platform, installation string, sdk SDK) bool {
	return org != uuid.Nil && app != uuid.Nil && platforms[platform] && installationPattern.MatchString(installation) && sdkNames[sdk.Name]
}

// Code is the code a session ran.
type Code struct {
	AppVersion   string    `json:"appVersion"`
	AppBuild     string    `json:"appBuild"`
	UpdateID     uuid.UUID `json:"updateId,omitzero"`
	BundleDigest string    `json:"bundleDigest,omitzero"`
	DartBuildID  string    `json:"dartBuildId,omitzero"`
	Debug        bool      `json:"debug,omitzero"`
}

// Session is one entry of a batch's sessions.
type Session struct {
	ID         uuid.UUID `json:"id"`
	StartedMs  int64     `json:"startedAt"`
	Foreground *bool     `json:"foreground"`
	Channel    string    `json:"channel,omitzero"`
	Code       Code      `json:"code"`
	// StartedAt is StartedMs after clock correction.
	StartedAt time.Time `json:"-"`
}

// Batch is a records call after decoding and judging each record.
type Batch struct {
	Protocol     int                       `json:"protocol"`
	ID           uuid.UUID                 `json:"batchId"`
	Org          uuid.UUID                 `json:"organizationId"`
	App          uuid.UUID                 `json:"appId"`
	Platform     string                    `json:"platform"`
	Installation string                    `json:"installationId"`
	Token        string                    `json:"token"`
	SDK          SDK                       `json:"sdk"`
	SentAt       int64                     `json:"sentAt"`
	RawDevice    map[string]jsontext.Value `json:"device"`
	Sessions     []Session                 `json:"sessions"`
	Dropped      map[string]int64          `json:"dropped"`
	RawRecords   []jsontext.Value          `json:"records"`
	Extra        jsontext.Value            `json:",embed"`

	// Device holds the known device members that passed their checks.
	Device  map[string]any `json:"-"`
	Records []Record       `json:"-"`
}

// Record is one record and how the decoder judged it. Kind is "" when the
// record had no known kind. An invalid record carries nothing else.
type Record struct {
	ID       uuid.UUID
	Kind     string
	Invalid  bool
	Time     time.Time
	Session  int
	Log      *Log
	Error    *Error
	Span     *Span
	Metric   *Metric
	Replay   *Replay
	Feedback *Feedback
	Profile  *Profile
	Status   string
	// DurationMs is a session record's duration, -1 when absent.
	DurationMs int64
}

type common struct {
	ID        uuid.UUID      `json:"id"`
	Kind      string         `json:"kind"`
	Time      int64          `json:"time"`
	Session   *int           `json:"session"`
	Screen    string         `json:"screen,omitzero"`
	Truncated bool           `json:"truncated,omitzero"`
	Extra     jsontext.Value `json:",embed"`
}

// Log is a log record, cleaned and redacted.
type Log struct {
	common
	Severity   string                    `json:"severity"`
	Body       string                    `json:"body"`
	Logger     string                    `json:"logger,omitzero"`
	RawAttrs   map[string]jsontext.Value `json:"attributes,omitzero"`
	Attributes map[string]any            `json:"-"`
	Trace      *TraceRef                 `json:"trace,omitzero"`
}

type sessionRecord struct {
	common
	Status     string `json:"status"`
	DurationMs *int64 `json:"durationMs"`
}

// Exception is one error of a cause chain.
type Exception struct {
	Type     string         `json:"type"`
	Message  string         `json:"message,omitzero"`
	Language string         `json:"language"`
	Frames   []Frame        `json:"frames"`
	Extra    jsontext.Value `json:",embed"`
}

// Frame is one stack frame.
type Frame struct {
	Function string `json:"function,omitzero"`
	File     string `json:"file,omitzero"`
	Module   string `json:"module,omitzero"`
	Line     int64  `json:"line,omitzero"`
	Column   int64  `json:"column,omitzero"`
	InApp    bool   `json:"inApp,omitzero"`
	Address  string `json:"address,omitzero"`
	Image    *int   `json:"image,omitzero"`
	// Context is the source around a frame the worker read from a source map; a device can't send it.
	Context *SourceContext `json:"context,omitzero"`
	Extra   jsontext.Value `json:",embed"`
}

// Thread is one thread of an error.
type Thread struct {
	Name     string  `json:"name,omitzero"`
	Failing  bool    `json:"failing,omitzero"`
	Language string  `json:"language"`
	Frames   []Frame `json:"frames"`
}

// Image is one loaded binary.
type Image struct {
	ID   string `json:"id"`
	Name string `json:"name,omitzero"`
	Base string `json:"base"`
}

// User names the end user; ID is replaced by IDHash before storing.
type User struct {
	ID     string `json:"id,omitzero"`
	IDHash string `json:"idHash,omitzero"`
}

// Error is an error record, cleaned and redacted. It is stored as JSON in the inbox.
type Error struct {
	common
	Exceptions   []Exception               `json:"exceptions"`
	Handled      *bool                     `json:"handled"`
	Mechanism    string                    `json:"mechanism"`
	Threads      []Thread                  `json:"threads,omitzero"`
	Images       []Image                   `json:"images,omitzero"`
	RawTrace     string                    `json:"rawTrace,omitzero"`
	Fingerprint  []string                  `json:"fingerprint,omitzero"`
	Steps        []jsontext.Value          `json:"steps,omitzero"`
	State        map[string]jsontext.Value `json:"state,omitzero"`
	User         *User                     `json:"user,omitzero"`
	Tags         map[string]string         `json:"tags,omitzero"`
	Flags        map[string]jsontext.Value `json:"flags,omitzero"`
	DataRevision *uuid.UUID                `json:"dataRevision,omitzero"`
	Location     *struct {
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	} `json:"location,omitzero"`
	LaunchCrash bool        `json:"launchCrash,omitzero"`
	Screenshot  *Screenshot `json:"screenshot,omitzero"`
	Frames      *Frames     `json:"frames,omitzero"`
	Report      *Report     `json:"report,omitzero"`
	// Symbolication is what the worker found for the error's frames; a device can't send it.
	Symbolication *Symbolication `json:"symbolication,omitzero"`
	// Grouping is how the worker grouped the error; a device can't send it.
	Grouping *Grouping `json:"grouping,omitzero"`
	// Contexts are the known context groups (since U2), each cleaned to its known members.
	Contexts map[string]jsontext.Value `json:"contexts,omitzero"`
	// SDKIntegrations is copied from the batch's sdk member; a device can't send it on a record.
	SDKIntegrations []string `json:"sdkIntegrations,omitzero"`
	// Trace is the span open when the error was captured (since U5).
	Trace *TraceRef `json:"trace,omitzero"`
	// Level is debug, info, warning, error or fatal (since S6); empty means error when handled, fatal when not.
	Level string `json:"level,omitzero"`
	// Extra is the app's additional data (since S6): flat keys with text, number or boolean values.
	Extra map[string]jsontext.Value `json:"extra,omitzero"`
	// ViewHierarchy is the native view tree at the error (since S6), without any text.
	ViewHierarchy *ViewNode `json:"viewHierarchy,omitzero"`
	// Country is the ISO code ingest looked up from the batch's address (since S6); a device can't send it.
	Country string `json:"country,omitzero"`
	// Attachments are files the app attached (since S6); their bytes arrive in slots of kind file.
	Attachments []FileRef `json:"attachments,omitzero"`
}

// ViewNode is one view of a view hierarchy (ADR-0051 §4).
type ViewNode struct {
	Class      string     `json:"class"`
	Identifier string     `json:"identifier,omitzero"`
	X          float64    `json:"x"`
	Y          float64    `json:"y"`
	Width      float64    `json:"width"`
	Height     float64    `json:"height"`
	Visible    bool       `json:"visible"`
	Children   []ViewNode `json:"children,omitzero"`
}

// Limits of S6's additions (ADR-0051).
const (
	maxExtraKeys     = 20
	maxViewNodes     = 1_000
	maxViewDepth     = 30
	MechanismMessage = "message"
)

var levels = map[string]bool{"debug": true, "info": true, "warning": true, "error": true, "fatal": true}

// checkViews cleans a view tree in place and reports whether it keeps within the node and depth limits.
func checkViews(n *ViewNode, depth int, count *int) bool {
	*count++
	if depth > maxViewDepth || *count > maxViewNodes || math.IsNaN(n.X+n.Y+n.Width+n.Height) || math.IsInf(n.X+n.Y+n.Width+n.Height, 0) ||
		n.Width < 0 || n.Height < 0 {
		return false
	}
	if n.Class = clean(n.Class, 256); n.Class == "" {
		return false
	}
	n.Identifier = clean(n.Identifier, 256)
	for i := range n.Children {
		if !checkViews(&n.Children[i], depth+1, count) {
			return false
		}
	}
	return true
}

// extra keeps an error's known-kind extra members, each value cleaned and redacted like a log body.
func extra(m map[string]jsontext.Value) (map[string]jsontext.Value, bool) {
	if len(m) > maxExtraKeys {
		return nil, false
	}
	out := map[string]jsontext.Value{}
	for k, v := range m {
		if len(k) < 1 || len(k) > 64 {
			return nil, false
		}
		switch v.Kind() {
		case '"':
			var s string
			if json.Unmarshal(v, &s) != nil {
				continue
			}
			b, _ := json.Marshal(textValue(k, s, 1024))
			out[k] = b
		case '0':
			var f float64
			if json.Unmarshal(v, &f) == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
				out[k] = v
			}
		case 't', 'f':
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

// Screenshot names the masked screen captured with an error (monitor-v1
// "Screenshots"); the image follows in its own upload.
type Screenshot struct {
	ID     uuid.UUID      `json:"id"`
	Width  int            `json:"width"`
	Height int            `json:"height"`
	Masks  []Mask         `json:"masks"`
	Extra  jsontext.Value `json:",embed"`
}

// Mask is a box the SDK painted over, in image pixels.
type Mask struct {
	X     int            `json:"x"`
	Y     int            `json:"y"`
	W     int            `json:"w"`
	H     int            `json:"h"`
	Kind  string         `json:"kind"`
	Extra jsontext.Value `json:",embed"`
}

// MaxScreenshotSide is the largest width or height of a screenshot, in pixels.
const MaxScreenshotSide = 1280

var maskKinds = map[string]bool{"text": true, "image": true, "input": true, "secure": true, "web": true, "video": true, "custom": true, "window": true}

func (s *Screenshot) valid() bool {
	if s.Extra != nil || s.ID.Version() != 7 || s.Width < 1 || s.Width > MaxScreenshotSide || s.Height < 1 || s.Height > MaxScreenshotSide ||
		s.Masks == nil || len(s.Masks) > 256 {
		return false
	}
	for _, m := range s.Masks {
		if m.Extra != nil || !maskKinds[m.Kind] || m.X < 0 || m.Y < 0 || m.W < 1 || m.H < 1 || m.X+m.W > s.Width || m.Y+m.H > s.Height {
			return false
		}
	}
	return true
}

// Frames names the masked frames of the 30 seconds before an error
// (monitor-v1 "Frames"); the bundle follows in its own upload.
type Frames struct {
	ID    uuid.UUID      `json:"id"`
	Items []FrameInfo    `json:"items"`
	Extra jsontext.Value `json:",embed"`
}

// FrameInfo is one frame: how long before the error it was taken, and its size.
type FrameInfo struct {
	T      int            `json:"t"`
	Width  int            `json:"width"`
	Height int            `json:"height"`
	Extra  jsontext.Value `json:",embed"`
}

// Frame limits: at most MaxFrames frames, MaxFrameSide pixels on a side, FrameWindowMs back.
const (
	MaxFrames     = 30
	MaxFrameSide  = 480
	FrameWindowMs = 30_000
)

func (f *Frames) valid() bool {
	if f.Extra != nil || f.ID.Version() != 7 || len(f.Items) < 1 || len(f.Items) > MaxFrames {
		return false
	}
	last := FrameWindowMs + 1
	for _, it := range f.Items {
		if it.Extra != nil || it.T < 0 || it.T >= last || it.Width < 1 || it.Width > MaxFrameSide || it.Height < 1 || it.Height > MaxFrameSide {
			return false
		}
		last = it.T
	}
	return true
}

// Replay is one 30-second segment of a recorded session (ADR-0056): A5's frames member, its time the segment's end.
type Replay struct {
	common
	Segment int    `json:"segment"`
	Frames  Frames `json:"frames"`
}

// MaxReplaySegments is how many segments a session sends: 30 minutes.
const MaxReplaySegments = 60

// Symbolication says whether an error's JavaScript frames were read with a
// source map: "ok", "missing" (none for BundleSHA256 yet) or "no_digest"
// (the app didn't report which bundle ran).
type Symbolication struct {
	Status       string `json:"status"`
	BundleSHA256 string `json:"bundleSha256,omitzero"`
}

// DecodeBatch parses a records call received at now. A batch-level problem
// is ErrBatch; everything below that level is judged per record.
func DecodeBatch(body []byte, now time.Time) (Batch, error) {
	var b Batch
	if json.Unmarshal(body, &b, strict) != nil || !accepts(b.Protocol) || b.Extra != nil || b.ID.Version() != 7 || b.SentAt <= 0 ||
		!target(b.Org, b.App, b.Platform, b.Installation, b.SDK) ||
		len(b.Sessions) == 0 || len(b.Sessions) > maxSessions || len(b.RawRecords) == 0 || len(b.RawRecords) > maxRecords {
		return Batch{}, ErrBatch
	}
	for reason, n := range b.Dropped {
		if n < 0 {
			return Batch{}, ErrBatch
		}
		if !droppedReasons[reason] {
			delete(b.Dropped, reason)
		}
	}
	b.SDK.Version = clean(b.SDK.Version, 32)
	b.SDK.Integrations = integrations(b.SDK.Integrations)
	shift := time.Duration(0)
	if d := now.Sub(time.UnixMilli(b.SentAt)); d > clockTolerance || d < -clockTolerance {
		shift = d
	}
	at := func(ms int64) time.Time {
		t := time.UnixMilli(ms).Add(shift)
		if t.After(now) {
			return now
		}
		return t
	}
	for i := range b.Sessions {
		s := &b.Sessions[i]
		if s.ID == uuid.Nil || s.StartedMs <= 0 || s.Foreground == nil {
			return Batch{}, ErrBatch
		}
		if s.StartedAt = at(s.StartedMs); s.StartedAt.Before(now.Add(-maxRecordAge)) {
			s.StartedAt = now.Add(-maxRecordAge)
		}
		if !channelPattern.MatchString(s.Channel) {
			s.Channel = ""
		}
		c := &s.Code
		c.AppVersion, c.AppBuild, c.DartBuildID = clean(c.AppVersion, 64), clean(c.AppBuild, 64), clean(c.DartBuildID, 64)
		if !digestPattern.MatchString(c.BundleDigest) {
			c.BundleDigest = ""
		}
	}
	b.Device = device(b.RawDevice)
	b.Records = make([]Record, len(b.RawRecords))
	for i, raw := range b.RawRecords {
		b.Records[i] = decodeRecord(raw, len(b.Sessions), b.Platform, now, at)
		if e := b.Records[i].Error; e != nil && !b.Records[i].Invalid {
			e.SDKIntegrations = b.SDK.Integrations
		}
	}
	return b, nil
}

func accepts(p int) bool {
	for _, v := range Protocols {
		if v == p {
			return true
		}
	}
	return false
}

// decodeRecord judges one record. at corrects a device time.
func decodeRecord(raw jsontext.Value, sessions int, platform string, now time.Time, at func(int64) time.Time) Record {
	var head struct {
		ID   uuid.UUID `json:"id"`
		Kind string    `json:"kind"`
	}
	_ = json.Unmarshal(raw, &head)
	out := Record{ID: head.ID, Invalid: true, DurationMs: -1}
	if statusKinds[head.Kind] {
		out.Kind = head.Kind
	}
	if len(raw) > maxRecordBytes || head.ID.Version() != 7 || out.Kind == "" {
		return out
	}
	var c *common
	ok := false
	switch out.Kind {
	case "log":
		var l Log
		if json.Unmarshal(raw, &l, strict) == nil {
			ok, c, out.Log = l.check(), &l.common, &l
		}
	case "error":
		var e Error
		if json.Unmarshal(raw, &e, strict) == nil {
			ok, c, out.Error = e.check(platform, at), &e.common, &e
		}
	case "span":
		var sp Span
		if json.Unmarshal(raw, &sp, strict) == nil {
			ok, c, out.Span = sp.check(), &sp.common, &sp
		}
	case "metric":
		var m Metric
		if json.Unmarshal(raw, &m, strict) == nil {
			ok, c, out.Metric = m.check(), &m.common, &m
		}
	case "replay":
		var rp Replay
		if json.Unmarshal(raw, &rp, strict) == nil {
			ok, c, out.Replay = rp.Segment >= 0 && rp.Segment < MaxReplaySegments && rp.Frames.valid(), &rp.common, &rp
		}
	case "profile":
		var pr Profile
		if json.Unmarshal(raw, &pr, strict) == nil {
			ok, c, out.Profile = pr.check(), &pr.common, &pr
		}
	case "feedback":
		var f Feedback
		if json.Unmarshal(raw, &f, strict) == nil {
			ok, c, out.Feedback = f.check(), &f.common, &f
		}
	case "session":
		var s sessionRecord
		if json.Unmarshal(raw, &s, strict) == nil && statuses[s.Status] && (s.DurationMs == nil || *s.DurationMs >= 0) {
			ok, c, out.Status = true, &s.common, s.Status
			if s.DurationMs != nil {
				out.DurationMs = min(*s.DurationMs, maxRecordAge.Milliseconds())
			}
		}
	}
	if !ok || c.Extra != nil || c.Time <= 0 || c.Session == nil || *c.Session < 0 || *c.Session >= sessions {
		return Record{ID: head.ID, Kind: out.Kind, Invalid: true, DurationMs: -1}
	}
	if out.Time = at(c.Time); out.Time.Before(now.Add(-maxRecordAge)) {
		return Record{ID: head.ID, Kind: out.Kind, Invalid: true, DurationMs: -1}
	}
	c.Screen = clean(c.Screen, 128)
	out.Session, out.Invalid = *c.Session, false
	return out
}

var statusKinds = map[string]bool{"log": true, "error": true, "session": true, "span": true, "metric": true, "replay": true, "feedback": true, "profile": true}

func (l *Log) check() bool {
	if !severities[l.Severity] || len(l.RawAttrs) > 32 || !l.Trace.valid() {
		return false
	}
	if l.Body = redactText(clean(l.Body, 8192)); l.Body == "" {
		return false
	}
	l.Logger = clean(l.Logger, 64)
	if len(l.RawAttrs) > 0 {
		l.Attributes = make(map[string]any, len(l.RawAttrs))
	}
	for k, v := range l.RawAttrs {
		if len(k) > 64 {
			return false
		}
		switch v.Kind() {
		case '"':
			var s string
			if json.Unmarshal(v, &s, jsontext.AllowInvalidUTF8(true)) != nil {
				return false
			}
			l.Attributes[k] = textValue(k, s, 1024)
		case '0':
			var f float64
			if json.Unmarshal(v, &f) != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return false
			}
			l.Attributes[k] = f
		case 't', 'f':
			l.Attributes[k] = v.Kind() == 't'
		default:
			return false
		}
	}
	l.RawAttrs = nil
	return true
}

// textValue cleans an attribute or tag value and redacts it by its key or its content.
func textValue(key, v string, max int) string {
	if secretKey(key) {
		return redacted
	}
	return redactText(clean(v, max))
}

func (e *Error) check(platform string, at func(int64) time.Time) bool {
	if n := len(e.Exceptions); n < 1 || n > 8 || e.Handled == nil || !mechanisms[e.Mechanism] || e.Symbolication != nil || e.Grouping != nil || e.SDKIntegrations != nil ||
		len(e.Threads) > 64 || len(e.Images) > 128 || len(e.Fingerprint) > 8 || len(e.Steps) > 100 ||
		len(e.Tags) > 16 || len(e.Flags) > 32 || (e.Screenshot != nil && !e.Screenshot.valid()) ||
		(e.Frames != nil && !e.Frames.valid()) || (e.Report != nil && !e.Report.valid(platform, e.Mechanism)) || !e.Trace.valid() ||
		(e.Level != "" && !levels[e.Level]) || e.Country != "" {
		return false
	}
	var ok bool
	if e.Extra, ok = extra(e.Extra); !ok {
		return false
	}
	if len(e.Attachments) > MaxFiles {
		return false
	}
	for i := range e.Attachments {
		f := &e.Attachments[i]
		if f.ID == uuid.Nil || !FileTypes[f.ContentType] || f.Size < 1 || f.Size > MaxFileBytes {
			return false
		}
		if f.Name = clean(f.Name, 128); f.Name == "" {
			return false
		}
	}
	if e.ViewHierarchy != nil {
		n := 0
		if !checkViews(e.ViewHierarchy, 1, &n) {
			return false
		}
	}
	for i := range e.Images {
		img := &e.Images[i]
		if !imageIDPattern.MatchString(img.ID) || !addressPattern.MatchString(img.Base) {
			return false
		}
		img.Name = clean(img.Name, 512)
	}
	for i := range e.Exceptions {
		x := &e.Exceptions[i]
		if x.Type = clean(x.Type, 256); x.Type == "" || x.Extra != nil || !languages[x.Language] || !frames(x.Frames, len(e.Images)) {
			return false
		}
		x.Message = redactText(clean(x.Message, 8192))
	}
	for i := range e.Threads {
		t := &e.Threads[i]
		if !languages[t.Language] || !frames(t.Frames, len(e.Images)) {
			return false
		}
		t.Name = clean(t.Name, 256)
	}
	e.RawTrace = redactTrace(clean(e.RawTrace, 32768))
	for i, f := range e.Fingerprint {
		if e.Fingerprint[i] = clean(f, 128); e.Fingerprint[i] == "" {
			return false
		}
	}
	steps := e.Steps[:0]
	for _, raw := range e.Steps {
		s, keep, ok := step(raw, at)
		if !ok {
			return false
		}
		if keep {
			steps = append(steps, s)
		}
	}
	e.Steps = steps
	e.State = state(e.State, platform)
	e.Contexts = contexts(e.Contexts)
	if e.User != nil {
		if e.User.IDHash != "" {
			return false
		}
		if e.User.ID = clean(e.User.ID, 128); e.User.ID == "" {
			e.User = nil
		}
	}
	for k, v := range e.Tags {
		if len(k) > 64 {
			return false
		}
		e.Tags[k] = textValue(k, v, 256)
	}
	return true
}

// frames checks a stack and cleans its names in place.
func frames(fs []Frame, images int) bool {
	if len(fs) > 50 {
		return false
	}
	for i := range fs {
		f := &fs[i]
		if f.Extra != nil || f.Context != nil || f.Line < 0 || f.Line > math.MaxInt32 || f.Column < 0 || f.Column > math.MaxInt32 ||
			(f.Address != "" && !addressPattern.MatchString(f.Address)) || (f.Image != nil && (*f.Image < 0 || *f.Image >= images)) {
			return false
		}
		f.Function, f.File, f.Module = clean(f.Function, 512), clean(f.File, 512), clean(f.Module, 256)
		if f.Function == "" && f.File == "" && f.Address == "" {
			return false
		}
	}
	return true
}

// stepMembers lists, per step type, the members it may have besides time and type.
var stepMembers = map[string]map[string]bool{
	"screen":      {"level": true, "name": true, "from": true},
	"lifecycle":   {"level": true, "event": true},
	"network":     {"level": true, "state": true},
	"http":        {"level": true, "method": true, "host": true, "path": true, "status": true, "durationMs": true},
	"log":         {"level": true, "severity": true, "body": true},
	"step":        {"level": true, "body": true},
	"tap":         {"level": true, "target": true},
	"orientation": {"level": true, "orientation": true},
	"device":      {"level": true, "event": true},
}

var stepEnums = map[string]map[string]bool{
	"event":       {"foreground": true, "background": true, "lowMemory": true},
	"state":       {"wifi": true, "cellular": true, "other": true, "none": true},
	"severity":    severities,
	"level":       severities,
	"orientation": {"portrait": true, "landscape": true},
}

// typeEnums overrides stepEnums for a member of one step type.
var typeEnums = map[string]map[string]bool{
	"device.event": {"batteryLow": true, "powerConnected": true, "powerDisconnected": true, "thermalWarning": true},
}

// stepText is the byte limit of each text member of a step, and whether it is redacted.
var stepText = map[string]struct {
	max    int
	redact bool
}{"name": {128, false}, "from": {128, false}, "method": {8, false}, "host": {255, false}, "path": {512, false}, "target": {128, true}}

// step checks one step and returns it cleaned. keep is false for an unknown
// type, which is dropped; ok is false when a known type breaks a rule.
func step(raw jsontext.Value, at func(int64) time.Time) (out jsontext.Value, keep, ok bool) {
	var m map[string]jsontext.Value
	if json.Unmarshal(raw, &m, jsontext.AllowInvalidUTF8(true)) != nil {
		return nil, false, false
	}
	var typ string
	var ms int64
	if json.Unmarshal(m["type"], &typ) != nil || json.Unmarshal(m["time"], &ms) != nil || ms <= 0 {
		return nil, false, false
	}
	allowed, known := stepMembers[typ]
	if !known {
		return nil, false, true
	}
	s := map[string]any{"type": typ, "time": at(ms).UnixMilli()}
	for k, v := range m {
		if k == "type" || k == "time" {
			continue
		}
		if !allowed[k] {
			return nil, false, false
		}
		switch k {
		case "status", "durationMs":
			var n int64
			if json.Unmarshal(v, &n) != nil || n < 0 || (k == "status" && n != 0 && (n < 100 || n > 599)) {
				return nil, false, false
			}
			s[k] = n
			continue
		}
		var str string
		if json.Unmarshal(v, &str, jsontext.AllowInvalidUTF8(true)) != nil {
			return nil, false, false
		}
		enum := stepEnums[k]
		if e := typeEnums[typ+"."+k]; e != nil {
			enum = e
		}
		switch {
		case enum != nil:
			if !enum[str] {
				return nil, false, false
			}
		case k == "body":
			limit := 256
			if typ == "log" {
				limit = 512
			}
			str = redactText(clean(str, limit))
		default:
			t := stepText[k]
			if str = clean(str, t.max); t.redact {
				str = redactText(str)
			}
		}
		if k == "path" {
			if i := strings.IndexAny(str, "?#"); i >= 0 {
				str = str[:i]
			}
		}
		s[k] = str
	}
	b, err := json.Marshal(s, json.Deterministic(true))
	if err != nil {
		return nil, false, false
	}
	return b, true, true
}

// stateKinds is the JSON kind each known state member must have; others are dropped.
var stateKinds = map[string]jsontext.Kind{"foreground": 'b', "uptimeMs": '0', "memoryFreeBytes": '0', "storageFreeBytes": '0',
	"battery": '0', "charging": 'b', "network": '"', "orientation": '"', "compromised": 'b'}

var stateEnums = map[string]map[string]bool{"network": stepEnums["state"], "orientation": {"portrait": true, "landscape": true}}

// state keeps the known members of an error's state that have the right
// kind, and drops free storage on iOS (ADR-0036 §29).
func state(m map[string]jsontext.Value, platform string) map[string]jsontext.Value {
	for k, v := range m {
		want, known := stateKinds[k]
		kind := v.Kind()
		if kind == 't' || kind == 'f' {
			kind = 'b'
		}
		keep := known && kind == want && !(k == "storageFreeBytes" && platform == "ios")
		if keep && want == '0' {
			var f float64
			keep = json.Unmarshal(v, &f) == nil && f >= 0 && (k != "battery" || f <= 100)
		}
		if keep && want == '"' {
			var s string
			keep = json.Unmarshal(v, &s) == nil && stateEnums[k][s]
		}
		if !keep {
			delete(m, k)
		}
	}
	return m
}

var deviceText = map[string]bool{"osVersion": true, "manufacturer": true, "model": true, "arch": true, "locale": true, "timezone": true,
	"osBuild": true, "kernelVersion": true}

// deviceRules are the device members that aren't free text (since U2).
var deviceRules = map[string]rule{
	"thermalState":     {kind: '"', enum: map[string]bool{"nominal": true, "fair": true, "serious": true, "critical": true}},
	"screenWidth":      {kind: '0', above: 0, max: 99999, whole: true},
	"screenHeight":     {kind: '0', above: 0, max: 99999, whole: true},
	"screenDensity":    {kind: '0', above: 0, max: 10},
	"processorCount":   {kind: '0', above: 0, max: 1024, whole: true},
	"memoryTotalBytes": {kind: '0', above: 0, max: math.MaxInt64, whole: true},
	"simulator":        {kind: 'b'},
}

// device keeps the known device members that pass their checks.
func device(m map[string]jsontext.Value) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		switch {
		case deviceText[k] && v.Kind() == '"':
			var s string
			if json.Unmarshal(v, &s, jsontext.AllowInvalidUTF8(true)) == nil {
				if s = clean(s, 64); s != "" {
					out[k] = s
				}
			}
		case deviceRules[k].kind != 0:
			if x, ok := deviceRules[k].value(v); ok {
				out[k] = x
			}
		}
	}
	delete(out, "class")
	if c := DeviceClass(out["memoryTotalBytes"], out["processorCount"]); c != "" {
		out["class"] = c
	}
	return out
}

// DeviceClass is high, medium or low from a device's memory and cores, or "" without both (ADR-0051 §7).
func DeviceClass(memory, cores any) string {
	m, ok1 := memory.(int64)
	c, ok2 := cores.(int64)
	switch {
	case !ok1 || !ok2:
		return ""
	case m >= 6<<30 && c >= 8:
		return "high"
	case m < 3<<30 || c <= 4:
		return "low"
	}
	return "medium"
}
