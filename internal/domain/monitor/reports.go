package monitor

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protowire"
)

// OS report kinds (monitor-v1 "Exit records"), and the content types their uploads carry.
const (
	KindANR        = "anr"
	KindTombstone  = "tombstone"
	ANRType        = "application/vnd.patchpilot.anr"
	TombstoneType  = "application/vnd.patchpilot.tombstone"
	MaxReportBody  = 2 << 20
	maxReportLines = 50_000
)

// Report names the OS report an exit record's upload carries.
type Report struct {
	ID    uuid.UUID      `json:"id"`
	Kind  string         `json:"kind"`
	Extra jsontext.Value `json:",embed"`
}

// valid says the report names a UUIDv7 and the kind its mechanism takes, on Android.
func (r *Report) valid(platform, mechanism string) bool {
	return r.Extra == nil && r.ID.Version() == 7 && platform == "android" &&
		((r.Kind == KindANR && mechanism == "osAnr") || (r.Kind == KindTombstone && mechanism == "osCrash"))
}

// images collects the binaries native frames name, at most 128.
type images struct {
	list  []Image
	index map[string]int
}

// frame is a native frame at rel in file, with its build ID and, when the
// report has it, the absolute pc. A file under /data/app/ is the app's own.
func (im *images) frame(file, buildID, function string, rel, pc uint64) Frame {
	f := Frame{Function: function, Module: clean(path.Base(file), 256), Address: fmt.Sprintf("0x%x", pc), InApp: strings.HasPrefix(file, "/data/app/")}
	if pc == 0 {
		f.Address, pc = fmt.Sprintf("0x%x", rel), rel
	}
	if !imageIDPattern.MatchString(buildID) {
		return f
	}
	key := file + "\x00" + buildID
	i, ok := im.index[key]
	if !ok {
		if len(im.list) == 128 {
			return f
		}
		i = len(im.list)
		im.index[key] = i
		im.list = append(im.list, Image{ID: buildID, Name: clean(file, 512), Base: fmt.Sprintf("0x%x", pc-rel)})
	}
	f.Image = &i
	return f
}

// ApplyReport fills an exit record from its OS report: threads and their
// frames, the failing thread's frames on the exception, and for a tombstone
// the signal as the exception's type and message. Nothing else of the report
// is kept. An error leaves e as it was.
func ApplyReport(e *Error, kind string, raw []byte) error {
	if len(e.Exceptions) == 0 {
		return errors.New("no exception")
	}
	var threads []Thread
	var typ, msg string
	im := &images{index: map[string]int{}}
	var err error
	switch kind {
	case KindANR:
		threads, err = parseANR(raw, im)
	case KindTombstone:
		threads, typ, msg, err = parseTombstone(raw, im)
	default:
		return fmt.Errorf("unknown report kind %q", kind)
	}
	if err != nil {
		return err
	}
	x := &e.Exceptions[0]
	for _, t := range threads {
		if !t.Failing {
			continue
		}
		x.Frames = nil
		for _, f := range t.Frames {
			if kind != KindANR || f.Address == "" {
				x.Frames = append(x.Frames, f)
			}
		}
		if kind == KindANR && len(x.Frames) == 0 {
			x.Frames = t.Frames
		}
	}
	if typ != "" {
		x.Type, x.Message = typ, clean(msg, 8192)
	}
	e.Threads, e.Images = threads, im.list
	return nil
}

var (
	anrThread = regexp.MustCompile(`^"(.*)"(?: daemon)? prio=\d+ tid=\d+ `)
	anrJava   = regexp.MustCompile(`^\s+at ([^\s(]+)\.([^.\s(]+)\(([^)]*)\)$`)
	anrNative = regexp.MustCompile(`^\s+native: #\d+ pc ([0-9a-f]+)\s+(\S+)(.*)$`)
	anrParen  = regexp.MustCompile(`\(([^()]*)\)`)
)

// parseANR reads the first process dump of an ANR trace: each thread with its
// Java frames and native frames, at most 64 threads of 50 frames. The thread
// named main is failing.
func parseANR(raw []byte, im *images) ([]Thread, error) {
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 64<<10), 64<<10)
	var threads []Thread
	var cur *Thread
	for n := 0; s.Scan() && n < maxReportLines; n++ {
		line := s.Text()
		if strings.HasPrefix(line, "----- end ") {
			break
		}
		if m := anrThread.FindStringSubmatch(line); m != nil {
			if len(threads) == 64 {
				break
			}
			threads = append(threads, Thread{Name: clean(m[1], 256), Failing: m[1] == "main", Language: "jvm", Frames: []Frame{}})
			cur = &threads[len(threads)-1]
			continue
		}
		if cur == nil || len(cur.Frames) == 50 {
			continue
		}
		if m := anrJava.FindStringSubmatch(line); m != nil {
			f := Frame{Module: clean(m[1], 256), Function: clean(m[2], 512)}
			if file, ln, ok := strings.Cut(m[3], ":"); ok {
				f.File = clean(file, 512)
				if n, err := strconv.ParseInt(ln, 10, 32); err == nil && n > 0 {
					f.Line = n
				}
			} else if m[3] != "Native method" && m[3] != "Unknown Source" {
				f.File = clean(m[3], 512)
			}
			cur.Frames = append(cur.Frames, f)
		} else if m := anrNative.FindStringSubmatch(line); m != nil {
			rel, err := strconv.ParseUint(m[1], 16, 64)
			if err != nil {
				continue
			}
			function, buildID := "", ""
			for _, p := range anrParen.FindAllStringSubmatch(m[3], -1) {
				switch {
				case strings.HasPrefix(p[1], "BuildId: "):
					buildID = strings.ToLower(strings.TrimPrefix(p[1], "BuildId: "))
				case strings.HasPrefix(p[1], "offset "):
				default:
					function, _, _ = strings.Cut(p[1], "+")
				}
			}
			cur.Frames = append(cur.Frames, im.frame(m[2], buildID, clean(function, 512), rel, 0))
		}
	}
	if len(threads) == 0 {
		return nil, errors.New("no threads in the ANR trace")
	}
	return threads, nil
}

// Field numbers of AOSP's debuggerd/proto/tombstone.proto.
const (
	tsTid, tsSignal, tsAbort, tsCauses, tsThreads   = 6, 10, 14, 15, 16
	sigName, sigCodeName, sigHasFault, sigFault     = 2, 4, 8, 9
	thID, thName, thBacktrace                       = 1, 2, 4
	bfRelPC, bfPC, bfFunction, bfFile, bfBuildID    = 1, 2, 4, 6, 8
	mapKey, mapValue, causeText                     = 1, 2, 1
	maxTombstoneThreads, maxFramesPerTombstoneThing = 64, 50
)

// field calls fn for each field of a protobuf message; a malformed message is an error.
func field(b []byte, fn func(num protowire.Number, typ protowire.Type, v []byte, n uint64) error) error {
	for len(b) > 0 {
		num, typ, l := protowire.ConsumeTag(b)
		if l < 0 {
			return errors.New("not a tombstone")
		}
		b = b[l:]
		var v []byte
		var n uint64
		switch typ {
		case protowire.VarintType:
			n, l = protowire.ConsumeVarint(b)
		case protowire.BytesType:
			v, l = protowire.ConsumeBytes(b)
		default:
			l = protowire.ConsumeFieldValue(num, typ, b)
		}
		if l < 0 {
			return errors.New("not a tombstone")
		}
		b = b[l:]
		if err := fn(num, typ, v, n); err != nil {
			return err
		}
	}
	return nil
}

// parseTombstone reads a tombstone's threads, crashing thread, signal and
// abort message. Registers, memory, mappings, logs and open files are skipped.
func parseTombstone(raw []byte, im *images) (threads []Thread, typ, msg string, err error) {
	var tid uint64
	var sigNameV, codeName, abort, cause string
	var fault uint64
	hasFault := false
	type rawThread struct {
		id    uint64
		value []byte
	}
	var raws []rawThread
	err = field(raw, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) error {
		switch {
		case num == tsTid && typ == protowire.VarintType:
			tid = n
		case num == tsAbort && typ == protowire.BytesType:
			abort = string(v)
		case num == tsCauses && typ == protowire.BytesType && cause == "":
			return field(v, func(num protowire.Number, typ protowire.Type, v []byte, _ uint64) error {
				if num == causeText && typ == protowire.BytesType {
					cause = string(v)
				}
				return nil
			})
		case num == tsSignal && typ == protowire.BytesType:
			return field(v, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) error {
				switch {
				case num == sigName && typ == protowire.BytesType:
					sigNameV = string(v)
				case num == sigCodeName && typ == protowire.BytesType:
					codeName = string(v)
				case num == sigHasFault && typ == protowire.VarintType:
					hasFault = n != 0
				case num == sigFault && typ == protowire.VarintType:
					fault = n
				}
				return nil
			})
		case num == tsThreads && typ == protowire.BytesType && len(raws) < maxTombstoneThreads:
			var t rawThread
			if err := field(v, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) error {
				switch {
				case num == mapKey && typ == protowire.VarintType:
					t.id = n
				case num == mapValue && typ == protowire.BytesType:
					t.value = v
				}
				return nil
			}); err != nil {
				return err
			}
			raws = append(raws, t)
		}
		return nil
	})
	if err != nil {
		return nil, "", "", err
	}
	if sigNameV == "" && len(raws) == 0 {
		return nil, "", "", errors.New("not a tombstone")
	}
	for _, rt := range raws {
		t := Thread{Language: "native", Failing: rt.id == tid, Frames: []Frame{}}
		if err := field(rt.value, func(num protowire.Number, typ protowire.Type, v []byte, _ uint64) error {
			switch {
			case num == thName && typ == protowire.BytesType:
				t.Name = clean(string(v), 256)
			case num == thBacktrace && typ == protowire.BytesType && len(t.Frames) < maxFramesPerTombstoneThing:
				var rel, pc uint64
				var fn, file, build string
				if err := field(v, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) error {
					switch {
					case num == bfRelPC && typ == protowire.VarintType:
						rel = n
					case num == bfPC && typ == protowire.VarintType:
						pc = n
					case num == bfFunction && typ == protowire.BytesType:
						fn = string(v)
					case num == bfFile && typ == protowire.BytesType:
						file = string(v)
					case num == bfBuildID && typ == protowire.BytesType:
						build = strings.ToLower(string(v))
					}
					return nil
				}); err != nil {
					return err
				}
				if pc < rel {
					pc = 0
				}
				t.Frames = append(t.Frames, im.frame(file, build, clean(fn, 512), rel, pc))
			}
			return nil
		}); err != nil {
			return nil, "", "", err
		}
		threads = append(threads, t)
	}
	parts := []string{}
	if codeName != "" {
		parts = append(parts, codeName)
	}
	if hasFault {
		parts = append(parts, fmt.Sprintf("fault address 0x%x", fault))
	}
	for _, s := range []string{abort, cause} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return threads, clean(cmpOr(sigNameV, "NativeCrash"), 256), strings.Join(parts, ", "), nil
}
