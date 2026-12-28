package signing

import (
	"encoding/json/jsontext"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Failure classes of a ui-v1 screen (spec ui-v1). ErrParse and ErrPath are shared with the other formats.
var (
	ErrLimit     = errors.New("limit")
	ErrComponent = errors.New("component")
	ErrAction    = errors.New("action")
	ErrBinding   = errors.New("binding")
)

// Limits on a ui-v1 screen document.
const (
	MaxScreenBytes   = 256 << 10
	MaxScreenNodes   = 2000
	MaxScreenDepth   = 24
	MaxChildren      = 200
	MaxScreenString  = 4096
	MaxCallArgs      = 16
	MaxCatalog       = 1000
	screenFormat     = 1
	maxSpacing       = 64
	maxSpacerSize    = 256
	maxImageSide     = 10000
	ScreenPathPrefix = "ui/"
)

var routePattern = regexp.MustCompile(`^/[a-z0-9/_-]{0,127}$`)

// Screen is a parsed ui-v1 document: a tree of catalog components. It holds data only; nothing in it runs.
type Screen struct {
	UI      int    `json:"ui"`
	ID      string `json:"screen"`
	Catalog int    `json:"catalog"`
	Root    Node   `json:"root"`
}

// Node is one component. Props depend on the type; Children only on containers; Action only where allowed.
type Node struct {
	Type     string         `json:"type"`
	Props    jsontext.Value `json:"props,omitzero"`
	Children []Node         `json:"children,omitzero"`
	Action   *Action        `json:"action,omitzero"`
}

// Action is what a tap asks the app to do. Exactly one of the three is set.
type Action struct {
	Navigate string                    `json:"navigate,omitzero"`
	OpenURL  string                    `json:"openUrl,omitzero"`
	Call     string                    `json:"call,omitzero"`
	Args     map[string]jsontext.Value `json:"args,omitzero"`
}

// Text is a literal string or a binding to a string config value of the same revision.
type Text struct {
	Value  string
	Config string
	Bound  bool
}

// UnmarshalJSON reads a string or {"$config": key}. checkText validates the key, so its failure keeps the
// binding class (decodeStrict reports every error from in here as parse).
func (t *Text) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return decodeStrict(b, &t.Value)
	}
	var bind struct {
		Config string `json:"$config"`
	}
	if err := decodeStrict(b, &bind); err != nil {
		return err
	}
	t.Config, t.Bound = bind.Config, true
	return nil
}

type kind struct {
	container bool
	action    string // "", "allowed" or "required"
	props     func() any
}

type (
	textProps struct {
		Value *Text  `json:"value"`
		Style string `json:"style,omitzero"`
		Tone  string `json:"tone,omitzero"`
	}
	imageProps struct {
		Src    string `json:"src"`
		Alt    *Text  `json:"alt"`
		Width  *int   `json:"width,omitzero"`
		Height *int   `json:"height,omitzero"`
	}
	buttonProps struct {
		Label *Text  `json:"label"`
		Style string `json:"style,omitzero"`
	}
	layoutProps struct {
		Gap     *int   `json:"gap,omitzero"`
		Padding *int   `json:"padding,omitzero"`
		Align   string `json:"align,omitzero"`
	}
	boxProps struct {
		Padding *int `json:"padding,omitzero"`
	}
	listProps struct {
		Gap *int `json:"gap,omitzero"`
	}
	spacerProps struct {
		Size *int `json:"size,omitzero"`
	}
	noProps     struct{}
	customProps struct {
		Name string                    `json:"name"`
		Args map[string]jsontext.Value `json:"args,omitzero"`
	}
)

// catalog1 is every component of catalog version 1.
var catalog1 = map[string]kind{
	"text":    {action: "allowed", props: func() any { return &textProps{} }},
	"image":   {action: "allowed", props: func() any { return &imageProps{} }},
	"button":  {action: "required", props: func() any { return &buttonProps{} }},
	"column":  {container: true, props: func() any { return &layoutProps{} }},
	"row":     {container: true, props: func() any { return &layoutProps{} }},
	"stack":   {container: true, props: func() any { return &boxProps{} }},
	"card":    {container: true, action: "allowed", props: func() any { return &boxProps{} }},
	"list":    {container: true, props: func() any { return &listProps{} }},
	"spacer":  {props: func() any { return &spacerProps{} }},
	"divider": {props: func() any { return &noProps{} }},
	"custom":  {action: "allowed", props: func() any { return &customProps{} }},
}

// ParseScreen strictly decodes and checks a ui-v1 screen for a device that renders catalog versions up to
// supportedCatalog. It checks no signature: a screen is a resource of a data revision that was verified first.
func ParseScreen(doc []byte, supportedCatalog int) (*Screen, error) {
	if len(doc) > MaxScreenBytes {
		return nil, fail(ErrLimit, "a screen is at most %d bytes", MaxScreenBytes)
	}
	var s Screen
	if err := decodeStrict(doc, &s); err != nil {
		return nil, err
	}
	switch {
	case s.UI != screenFormat:
		return nil, fail(ErrParse, "ui must be 1")
	case !channelPattern.MatchString(s.ID):
		return nil, fail(ErrParse, "screen must match %s", channelPattern)
	case s.Catalog < 1 || s.Catalog > MaxCatalog:
		return nil, fail(ErrParse, "catalog is 1 to %d", MaxCatalog)
	case s.Catalog > supportedCatalog:
		return nil, fail(ErrComponent, "the screen needs catalog %d; this app renders up to %d", s.Catalog, supportedCatalog)
	}
	count := 0
	if err := checkNode(&s.Root, 1, &count); err != nil {
		return nil, err
	}
	return &s, nil
}

func checkNode(n *Node, depth int, count *int) error {
	if *count++; *count > MaxScreenNodes {
		return fail(ErrLimit, "a screen has at most %d components", MaxScreenNodes)
	}
	if depth > MaxScreenDepth {
		return fail(ErrLimit, "components nest at most %d deep", MaxScreenDepth)
	}
	k, ok := catalog1[n.Type]
	if !ok {
		return fail(ErrComponent, "unknown component %q", n.Type)
	}
	if n.Children != nil && !k.container {
		return fail(ErrParse, "%s has no children", n.Type)
	}
	if len(n.Children) > MaxChildren {
		return fail(ErrLimit, "a component has at most %d children", MaxChildren)
	}
	if err := checkProps(n.Type, n.Props, k.props()); err != nil {
		return err
	}
	switch {
	case n.Action != nil && k.action == "":
		return fail(ErrAction, "%s takes no action", n.Type)
	case n.Action == nil && k.action == "required":
		return fail(ErrAction, "%s needs an action", n.Type)
	case n.Action != nil:
		if err := n.Action.check(); err != nil {
			return err
		}
	}
	for i := range n.Children {
		if err := checkNode(&n.Children[i], depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func checkProps(typ string, raw jsontext.Value, p any) error {
	if len(raw) == 0 {
		raw = jsontext.Value("{}")
	}
	if err := decodeStrict(raw, p); err != nil {
		return err
	}
	bad := func(what string) error { return fail(ErrParse, "%s: %s", typ, what) }
	switch p := p.(type) {
	case *textProps:
		if p.Value == nil {
			return bad("value is required")
		}
		if !oneOf(p.Style, "", "title", "headline", "body", "caption") || !oneOf(p.Tone, "", "default", "muted", "accent", "danger") {
			return bad("unknown style or tone")
		}
		return checkText(p.Value)
	case *imageProps:
		if p.Alt == nil {
			return bad("alt is required")
		}
		if err := CheckPath(p.Src); err != nil || strings.HasPrefix(p.Src, ScreenPathPrefix) {
			return fail(ErrPath, "image src %q must be an image resource path", p.Src)
		}
		if !inRange(p.Width, 1, maxImageSide) || !inRange(p.Height, 1, maxImageSide) || (p.Width == nil) != (p.Height == nil) {
			return bad("width and height go together, 1 to 10000")
		}
		return checkText(p.Alt)
	case *buttonProps:
		if p.Label == nil {
			return bad("label is required")
		}
		if !oneOf(p.Style, "", "primary", "secondary", "plain") {
			return bad("unknown style")
		}
		return checkText(p.Label)
	case *layoutProps:
		if !inRange(p.Gap, 0, maxSpacing) || !inRange(p.Padding, 0, maxSpacing) || !oneOf(p.Align, "", "start", "center", "end", "stretch") {
			return bad("gap and padding are 0 to 64; align is start, center, end or stretch")
		}
	case *boxProps:
		if !inRange(p.Padding, 0, maxSpacing) {
			return bad("padding is 0 to 64")
		}
	case *listProps:
		if !inRange(p.Gap, 0, maxSpacing) {
			return bad("gap is 0 to 64")
		}
	case *spacerProps:
		if !inRange(p.Size, 0, maxSpacerSize) {
			return bad("size is 0 to 256")
		}
	case *customProps:
		if !keyPattern.MatchString(p.Name) {
			return bad("name must be a key like " + keyPattern.String())
		}
		return checkArgs(p.Args)
	}
	return nil
}

func (a *Action) check() error {
	set := 0
	for _, s := range []string{a.Navigate, a.OpenURL, a.Call} {
		if s != "" {
			set++
		}
	}
	switch {
	case set != 1:
		return fail(ErrAction, "an action is exactly one of navigate, openUrl or call")
	case a.Args != nil && a.Call == "":
		return fail(ErrAction, "only call takes args")
	case a.Navigate != "" && !routePattern.MatchString(a.Navigate):
		return fail(ErrAction, "navigate needs a route like %s", routePattern)
	case a.OpenURL != "" && !keyPattern.MatchString(a.OpenURL):
		return fail(ErrBinding, "openUrl names a config key, got %q", a.OpenURL)
	case a.Call != "" && !keyPattern.MatchString(a.Call):
		return fail(ErrAction, "call needs a name like %s", keyPattern)
	}
	if err := checkArgs(a.Args); err != nil {
		return fail(ErrAction, "%v", err)
	}
	return nil
}

// checkArgs allows up to 16 scalar arguments: strings, integers and booleans.
func checkArgs(args map[string]jsontext.Value) error {
	if len(args) > MaxCallArgs {
		return fail(ErrLimit, "at most %d args", MaxCallArgs)
	}
	for k, v := range args {
		if !keyPattern.MatchString(k) {
			return fail(ErrParse, "invalid arg name %q", k)
		}
		switch v.Kind() {
		case '"':
			var s string
			if err := decodeStrict(v, &s); err != nil {
				return err
			}
			if err := checkString(s); err != nil {
				return err
			}
		case 't', 'f':
		case '0':
			var n int64
			if err := decodeStrict(v, &n); err != nil {
				return fail(ErrParse, "arg %q must be an integer", k)
			}
		default:
			return fail(ErrParse, "arg %q must be a string, integer or boolean", k)
		}
	}
	return nil
}

func checkText(t *Text) error {
	if t.Bound {
		if !keyPattern.MatchString(t.Config) {
			return fail(ErrBinding, "a binding needs a config key, got %q", t.Config)
		}
		return nil
	}
	return checkString(t.Value)
}

func checkString(s string) error {
	if len(s) > MaxScreenString || !utf8.ValidString(s) {
		return fail(ErrLimit, "a string is at most %d bytes of UTF-8", MaxScreenString)
	}
	return nil
}

// Resolve checks a parsed screen against the revision it came from: every text binding names a string config
// value, every openUrl names a string config value holding an https URL, and every image src is a resource of
// the revision with an image content type. A screen that fails is not shown.
func (s *Screen) Resolve(config map[string]TypedValue, resources map[string]string) error {
	return s.Root.resolve(config, resources)
}

func (n *Node) resolve(config map[string]TypedValue, resources map[string]string) error {
	str := func(key string) (string, error) {
		v, ok := config[key]
		if !ok || v.Type != "string" {
			return "", fail(ErrBinding, "%q is not a string config value of this revision", key)
		}
		var s string
		if err := decodeStrict(v.Value, &s); err != nil {
			return "", err
		}
		return s, nil
	}
	text := func(t *Text) error {
		if t == nil || !t.Bound {
			return nil
		}
		_, err := str(t.Config)
		return err
	}
	p := catalog1[n.Type].props()
	if len(n.Props) > 0 {
		if err := decodeStrict(n.Props, p); err != nil {
			return err
		}
	}
	var err error
	switch p := p.(type) {
	case *textProps:
		err = text(p.Value)
	case *buttonProps:
		err = text(p.Label)
	case *imageProps:
		if err = text(p.Alt); err == nil && !strings.HasPrefix(resources[p.Src], "image/") {
			err = fail(ErrPath, "image %q is not an image resource of this revision", p.Src)
		}
	}
	if err != nil {
		return err
	}
	if n.Action != nil && n.Action.OpenURL != "" {
		raw, err := str(n.Action.OpenURL)
		if err != nil {
			return err
		}
		if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fail(ErrBinding, "openUrl %q must hold an https URL", n.Action.OpenURL)
		}
	}
	for i := range n.Children {
		if err := n.Children[i].resolve(config, resources); err != nil {
			return err
		}
	}
	return nil
}

func oneOf(s string, options ...string) bool { return slices.Contains(options, s) }

func inRange(n *int, lo, hi int) bool { return n == nil || (*n >= lo && *n <= hi) }
