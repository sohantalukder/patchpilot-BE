package worker

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/nativelines"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// maxFrames is how many frames an exception or thread may hold (monitor-v1).
const maxFrames = 50

// libraryPackages are class name prefixes that are never the app's own code.
// shortcut: the worker doesn't know the app's package, so a retraced JVM frame
// is in the app unless it is under one of these; send the package with the
// session if customers' libraries show up as their code.
var libraryPackages = []string{"java.", "javax.", "kotlin.", "kotlinx.", "android.", "androidx.", "com.android.", "dalvik.", "sun.",
	"com.google.", "okhttp3.", "okio.", "com.facebook.", "io.flutter.", "dev.patchpilot."}

// symbolFiles finds and caches one error's ready symbol files, by kind and debug ID.
type symbolFiles struct {
	ctx   context.Context
	q     *workerstore.Queries
	l     *Lookups
	org   uuid.UUID
	app   uuid.UUID
	found map[string]any
}

// get is the parsed file of kind for debugID, or nil when none is ready.
func (s *symbolFiles) get(kind, debugID string) (any, error) {
	key := kind + "/" + debugID
	if v, ok := s.found[key]; ok {
		return v, nil
	}
	var v any
	_, err := s.q.ReadySymbolFile(s.ctx, workerstore.ReadySymbolFileParams{OrgID: s.org, AppID: s.app, Kind: kind, DebugID: debugID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		if v, err = s.l.get(s.ctx, s.org, s.app, kind, debugID); err != nil {
			return nil, err
		}
	}
	s.found[key] = v
	return v, nil
}

// symbolicateAndroid rewrites an error's JVM frames with the R8 mapping of
// its app build, its native frames with their images' line tables, and an
// obfuscated Dart trace with the line table of its build ID (monitor-v1
// "Symbol files"). On iOS only native frames apply, with dSYM line tables
// (ADR-0054 §4). A missing file leaves frames as they are.
func symbolicateAndroid(ctx context.Context, q *workerstore.Queries, l *Lookups, org uuid.UUID, r workerstore.ClaimInboxRow, e *monitor.Error, appBuild string) error {
	if l == nil || (r.Platform != "android" && r.Platform != "ios") {
		return nil
	}
	if r.Platform == "ios" {
		s := &symbolFiles{ctx: ctx, q: q, l: l, org: org, app: r.AppID, found: map[string]any{}}
		for _, frames := range append(exceptionFrames(e), threadFrames(e)...) {
			if frames.lang != "native" {
				continue
			}
			if _, err := s.native(*frames.list, e.Images); err != nil {
				return err
			}
		}
		return nil
	}
	s := &symbolFiles{ctx: ctx, q: q, l: l, org: org, app: r.AppID, found: map[string]any{}}
	fix := func(lang string, frames []monitor.Frame) ([]monitor.Frame, error) {
		switch lang {
		case "jvm":
			return s.retrace(frames, appBuild)
		case "native":
			return s.native(frames, e.Images)
		}
		return frames, nil
	}
	for i := range e.Exceptions {
		x := &e.Exceptions[i]
		var err error
		if x.Language == "dart" && len(x.Frames) == 0 && e.RawTrace != "" {
			if x.Frames, err = s.dart(e.RawTrace); err == nil {
				err = s.deobfuscate(x, e.RawTrace)
			}
		} else {
			x.Frames, err = fix(x.Language, x.Frames)
		}
		if err != nil {
			return err
		}
	}
	for i := range e.Threads {
		t := &e.Threads[i]
		var err error
		if t.Frames, err = fix(t.Language, t.Frames); err != nil {
			return err
		}
		if t.Language == "jvm" {
			if t.Frames, err = s.native(t.Frames, e.Images); err != nil {
				return err
			}
		}
	}
	return nil
}

// retrace expands each JVM frame the mapping knows into its original frames.
func (s *symbolFiles) retrace(frames []monitor.Frame, appBuild string) ([]monitor.Frame, error) {
	if appBuild == "" || len(frames) == 0 {
		return frames, nil
	}
	v, err := s.get(monitor.SymbolR8, appBuild)
	if v == nil || err != nil {
		return frames, err
	}
	m := v.(*monitor.R8Map)
	out := make([]monitor.Frame, 0, len(frames))
	for _, f := range frames {
		orig := m.Retrace(f.Module, f.Function, int(f.Line))
		if f.Address != "" || len(orig) == 0 {
			out = append(out, f)
			continue
		}
		for _, o := range orig {
			out = append(out, monitor.Frame{Module: o.Class, Function: o.Method, File: o.File, Line: int64(o.Line), InApp: appClass(o.Class)})
		}
	}
	return out[:min(len(out), maxFrames)], nil
}

func appClass(class string) bool {
	for _, p := range libraryPackages {
		if strings.HasPrefix(class, p) {
			return false
		}
	}
	return true
}

// native names each native frame whose image has a ready line table.
func (s *symbolFiles) native(frames []monitor.Frame, images []monitor.Image) ([]monitor.Frame, error) {
	for i := range frames {
		f := &frames[i]
		if f.Image == nil || *f.Image >= len(images) {
			continue
		}
		img := images[*f.Image]
		addr, err1 := strconv.ParseUint(strings.TrimPrefix(f.Address, "0x"), 16, 64)
		base, err2 := strconv.ParseUint(strings.TrimPrefix(img.Base, "0x"), 16, 64)
		if err1 != nil || err2 != nil || addr < base {
			continue
		}
		v, err := s.get(monitor.SymbolNative, img.ID)
		if err != nil {
			return nil, err
		}
		if v == nil {
			continue
		}
		if fn, file, line, ok := v.(nativelines.Table).Lookup(addr - base); ok {
			f.Function, f.File, f.Line = cmpOr(fn, f.Function), file, int64(line)
		}
	}
	return frames, nil
}

var (
	dartBuildID = regexp.MustCompile(`(?m)^build_id: '([0-9a-f]{8,64})'`)
	dartVirt    = regexp.MustCompile(`(?m)^\s*#\d+ abs [0-9a-f]+ virt ([0-9a-f]+)`)
)

// dart turns a --split-debug-info trace into frames from the line table of
// its build ID; without one it gives no frames.
func (s *symbolFiles) dart(raw string) ([]monitor.Frame, error) {
	id := dartBuildID.FindStringSubmatch(raw)
	if id == nil {
		return []monitor.Frame{}, nil
	}
	v, err := s.get(monitor.SymbolNative, id[1])
	if v == nil || err != nil {
		return []monitor.Frame{}, err
	}
	t := v.(nativelines.Table)
	out := []monitor.Frame{}
	for _, m := range dartVirt.FindAllStringSubmatch(raw, maxFrames) {
		addr, err := strconv.ParseUint(m[1], 16, 64)
		if err != nil {
			continue
		}
		f := monitor.Frame{Address: fmt.Sprintf("0x%x", addr)}
		if fn, file, line, ok := t.Lookup(addr); ok {
			f.Function, f.File, f.Line = fn, file, int64(line)
			f.InApp = file != "" && !strings.HasPrefix(file, "dart:") && !strings.HasPrefix(file, "package:flutter/")
		}
		out = append(out, f)
	}
	return out, nil
}

// deobfuscate renames an obfuscated Dart exception's type and frame names with
// the Flutter obfuscation map of its build ID, so it groups by original names.
func (s *symbolFiles) deobfuscate(x *monitor.Exception, raw string) error {
	id := dartBuildID.FindStringSubmatch(raw)
	if id == nil {
		return nil
	}
	v, err := s.get(monitor.SymbolDartMap, id[1])
	if v == nil || err != nil {
		return err
	}
	m := v.(monitor.DartMap)
	x.Type = m.Rename(x.Type)
	for i := range x.Frames {
		x.Frames[i].Function = m.Rename(x.Frames[i].Function)
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// stack is one exception's or thread's frames and their language.
type stack struct {
	lang string
	list *[]monitor.Frame
}

func exceptionFrames(e *monitor.Error) []stack {
	out := make([]stack, len(e.Exceptions))
	for i := range e.Exceptions {
		out[i] = stack{e.Exceptions[i].Language, &e.Exceptions[i].Frames}
	}
	return out
}

func threadFrames(e *monitor.Error) []stack {
	out := make([]stack, len(e.Threads))
	for i := range e.Threads {
		out[i] = stack{e.Threads[i].Language, &e.Threads[i].Frames}
	}
	return out
}
