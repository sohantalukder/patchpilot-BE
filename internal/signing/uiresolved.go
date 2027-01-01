package signing

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ScreenCatalog is the newest catalog the SDKs render. The server checks screens against it when a revision is
// drafted; raise it with each new catalog.
const ScreenCatalog = 1

// ResolvedJSON is the screen in ui-v1's resolved form, byte for byte what the Kotlin and Swift SDKs hand to other
// hosts: every prop filled in, texts as plain strings, an image's file from file(src), openUrl as its URL. It needs a
// screen that passed Resolve against the same config.
func (s *Screen) ResolvedJSON(config map[string]TypedValue, file func(src string) string) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, `{"ui":1,"screen":%s,"catalog":%d,"root":`, quote(s.ID), s.Catalog)
	if err := s.Root.resolved(&b, config, file); err != nil {
		return nil, err
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

type member struct {
	key string
	raw string // JSON text; empty means leave the member out
}

func (n *Node) resolved(b *strings.Builder, config map[string]TypedValue, file func(string) string) error {
	str := func(key string) string {
		var s string
		_ = decodeStrict(config[key].Value, &s)
		return s
	}
	text := func(t *Text) string {
		if t.Bound {
			return quote(str(t.Config))
		}
		return quote(t.Value)
	}
	or := func(s, def string) string {
		if s == "" {
			return quote(def)
		}
		return quote(s)
	}
	num := func(n *int) string {
		if n == nil {
			return "0"
		}
		return strconv.Itoa(*n)
	}
	opt := func(n *int) string {
		if n == nil {
			return ""
		}
		return strconv.Itoa(*n)
	}
	p := catalog1[n.Type].props()
	if len(n.Props) > 0 {
		if err := decodeStrict(n.Props, p); err != nil {
			return err
		}
	}
	var props []member
	switch p := p.(type) {
	case *textProps:
		props = []member{{"value", text(p.Value)}, {"style", or(p.Style, "body")}, {"tone", or(p.Tone, "default")}}
	case *imageProps:
		props = []member{{"file", quote(file(p.Src))}, {"alt", text(p.Alt)}, {"width", opt(p.Width)}, {"height", opt(p.Height)}}
	case *buttonProps:
		props = []member{{"label", text(p.Label)}, {"style", or(p.Style, "primary")}}
	case *layoutProps:
		props = []member{{"gap", num(p.Gap)}, {"padding", num(p.Padding)}, {"align", or(p.Align, "start")}}
	case *boxProps:
		props = []member{{"padding", num(p.Padding)}}
	case *listProps:
		props = []member{{"gap", num(p.Gap)}}
	case *spacerProps:
		props = []member{{"size", num(p.Size)}}
	case *customProps:
		args, err := resolvedArgs(p.Args)
		if err != nil {
			return err
		}
		props = []member{{"name", quote(p.Name)}, {"args", args}}
	}
	fmt.Fprintf(b, `{"type":%s,"props":`, quote(n.Type))
	writeObject(b, props)
	if a := n.Action; a != nil {
		b.WriteString(`,"action":`)
		switch {
		case a.Navigate != "":
			writeObject(b, []member{{"navigate", quote(a.Navigate)}})
		case a.OpenURL != "":
			writeObject(b, []member{{"openUrl", quote(str(a.OpenURL))}})
		default:
			args, err := resolvedArgs(a.Args)
			if err != nil {
				return err
			}
			writeObject(b, []member{{"call", quote(a.Call)}, {"args", args}})
		}
	}
	if catalog1[n.Type].container {
		b.WriteString(`,"children":[`)
		for i := range n.Children {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := n.Children[i].resolved(b, config, file); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	}
	b.WriteByte('}')
	return nil
}

// resolvedArgs writes args in key order with integers in canonical form, as the SDKs do.
func resolvedArgs(args map[string]jsontext.Value) (string, error) {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []member
	for _, k := range keys {
		v := args[k]
		switch v.Kind() {
		case '"':
			var s string
			if err := decodeStrict(v, &s); err != nil {
				return "", err
			}
			out = append(out, member{k, quote(s)})
		case '0':
			var n int64
			if err := decodeStrict(v, &n); err != nil {
				return "", err
			}
			out = append(out, member{k, strconv.FormatInt(n, 10)})
		default:
			out = append(out, member{k, string(v)})
		}
	}
	var b strings.Builder
	writeObject(&b, out)
	return b.String(), nil
}

func writeObject(b *strings.Builder, members []member) {
	b.WriteByte('{')
	first := true
	for _, m := range members {
		if m.raw == "" {
			continue
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.WriteString(quote(m.key))
		b.WriteByte(':')
		b.WriteString(m.raw)
	}
	b.WriteByte('}')
}

// quote escapes only '"', '\' and control characters, as the SDKs' JSON writers do.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
