package monitor

import (
	"slices"
	"strings"
)

// Profile is the main thread's stack sampled while a screen loaded (ADR-0058): each distinct frame once, and samples
// that name frames by index, innermost first.
type Profile struct {
	common
	TraceID string          `json:"traceId"`
	Frames  []ProfileFrame  `json:"frames"`
	Samples []ProfileSample `json:"samples"`
}

// ProfileFrame is one distinct frame of a profile.
type ProfileFrame struct {
	Function string `json:"function"`
	Module   string `json:"module,omitzero"`
	File     string `json:"file,omitzero"`
	Line     int64  `json:"line,omitzero"`
	InApp    bool   `json:"inApp,omitzero"`
}

// ProfileSample is one reading of the stack, T milliseconds after the profile started.
type ProfileSample struct {
	T     int   `json:"t"`
	Stack []int `json:"stack"`
}

// Profile limits: 10 seconds of 10 ms samples, 128 frames deep.
const (
	MaxProfileSamples = 1000
	MaxProfileMs      = 10_000
	maxProfileFrames  = 4000
	maxProfileDepth   = 128
)

func (p *Profile) check() bool {
	if !traceIDPattern.MatchString(p.TraceID) || len(p.Frames) == 0 || len(p.Frames) > maxProfileFrames ||
		len(p.Samples) == 0 || len(p.Samples) > MaxProfileSamples {
		return false
	}
	for i := range p.Frames {
		f := &p.Frames[i]
		f.Function, f.Module, f.File = clean(f.Function, 512), clean(f.Module, 256), clean(f.File, 512)
		if f.Function == "" || f.Line < 0 || f.Line > 1<<31-1 {
			return false
		}
	}
	last := -1
	for _, s := range p.Samples {
		if s.T < last || s.T > MaxProfileMs || len(s.Stack) == 0 || len(s.Stack) > maxProfileDepth {
			return false
		}
		last = s.T
		for _, i := range s.Stack {
			if i < 0 || i >= len(p.Frames) {
				return false
			}
		}
	}
	return true
}

// DurationMs is how long the profile ran: its last sample's time.
func (p *Profile) DurationMs() int { return p.Samples[len(p.Samples)-1].T }

// FunctionTime is a function's self time across profiles: the time it was the innermost frame.
type FunctionTime struct {
	Function, Module string
	InApp            bool
	SelfMs           int
}

// sampleMs is how long a sample with no later one stands for: the sampling interval.
const sampleMs = 10

// SelfTimes adds up each function's self time across profiles, most first, at most max, with the total sampled time.
// A sample stands until the next one, at most 100 ms, so a gap where the sampler fell behind doesn't count as time.
func SelfTimes(profiles []Profile, max int) ([]FunctionTime, int) {
	type key struct{ fn, mod string }
	sums := map[key]*FunctionTime{}
	total := 0
	for _, p := range profiles {
		for i, s := range p.Samples {
			if len(s.Stack) == 0 || s.Stack[0] >= len(p.Frames) {
				continue
			}
			dt := sampleMs
			if i+1 < len(p.Samples) {
				dt = min(100, p.Samples[i+1].T-s.T)
			}
			f := p.Frames[s.Stack[0]]
			k := key{f.Function, f.Module}
			if sums[k] == nil {
				sums[k] = &FunctionTime{Function: f.Function, Module: f.Module, InApp: f.InApp}
			}
			sums[k].SelfMs += dt
			total += dt
		}
	}
	out := make([]FunctionTime, 0, len(sums))
	for _, v := range sums {
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b FunctionTime) int {
		if a.SelfMs != b.SelfMs {
			return b.SelfMs - a.SelfMs
		}
		return strings.Compare(a.Function, b.Function)
	})
	return out[:min(len(out), max)], total
}
