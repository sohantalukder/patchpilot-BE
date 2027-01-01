package monitor

import (
	"encoding/json/jsontext"
	"testing"
)

func TestDeviceClass(t *testing.T) {
	gib := int64(1 << 30)
	for _, c := range []struct {
		memory, cores any
		want          string
	}{
		{8 * gib, int64(8), "high"},
		{8 * gib, int64(6), "medium"},
		{4 * gib, int64(8), "medium"},
		{2 * gib, int64(8), "low"},
		{8 * gib, int64(4), "low"},
		{nil, int64(8), ""},
	} {
		if got := DeviceClass(c.memory, c.cores); got != c.want {
			t.Errorf("DeviceClass(%v, %v) = %q, want %q", c.memory, c.cores, got, c.want)
		}
	}
	d := device(map[string]jsontext.Value{"memoryTotalBytes": jsontext.Value("8589934592"), "processorCount": jsontext.Value("8"), "class": jsontext.Value(`"low"`)})
	if d["class"] != "high" {
		t.Errorf("device class = %v; a device can't set it", d["class"])
	}
}

func TestErrorExtrasAndViews(t *testing.T) {
	long := make([]byte, 2000)
	for i := range long {
		long[i] = 'a'
	}
	m, ok := extra(map[string]jsontext.Value{"cart": jsontext.Value(`"4 items"`), "total": jsontext.Value("12.5"), "paid": jsontext.Value("true"),
		"nested": jsontext.Value(`{"a":1}`), "password": jsontext.Value(`"hunter2"`), "long": jsontext.Value(`"` + string(long) + `"`)})
	if !ok || string(m["cart"]) != `"4 items"` || string(m["total"]) != "12.5" || string(m["paid"]) != "true" || m["nested"] != nil ||
		string(m["password"]) != `"[redacted]"` || len(m["long"]) > 1026 {
		t.Fatalf("extra = %v, %v", m, ok)
	}
	many := map[string]jsontext.Value{}
	for i := range 21 {
		many[string(rune('a'+i))] = jsontext.Value("1")
	}
	if _, ok := extra(many); ok {
		t.Fatal("21 extra keys accepted")
	}
	root := ViewNode{Class: "DecorView", Width: 390, Height: 844, Visible: true, Children: []ViewNode{{Class: "Button", Identifier: "pay", X: 10, Y: 700, Width: 370, Height: 44, Visible: true}}}
	n := 0
	if !checkViews(&root, 1, &n) || n != 2 {
		t.Fatalf("a small tree: %d nodes", n)
	}
	deep := ViewNode{Class: "V"}
	at := &deep
	for range maxViewDepth {
		at.Children = []ViewNode{{Class: "V"}}
		at = &at.Children[0]
	}
	n = 0
	if checkViews(&deep, 1, &n) {
		t.Fatal("a tree past 30 levels accepted")
	}
}
