package monitor

import (
	"reflect"
	"testing"
)

const r8Sample = `# compiler: R8
# {"id":"com.android.tools.r8.mapping","version":"2.2"}
com.example.app.MainActivity -> a.a:
# {"id":"sourceFile","fileName":"MainActivity.kt"}
    android.widget.Button button -> a
    1:4:void onCreate(android.os.Bundle):20:23 -> onCreate
    5:5:void com.example.app.Checkout.total(int):41:41 -> b
    5:5:void pay():60 -> b
    5:5:void onClick(android.view.View):33 -> b
    6:6:void lambda$onClick$0():70:70 -> b
    # {"id":"com.android.tools.r8.synthesized"}
    void reset() -> c
com.example.app.Checkout -> a.b:
# {"id":"sourceFile","fileName":"Checkout.kt"}
    1:1:int count():9:9 -> a
`

func TestRetrace(t *testing.T) {
	m, err := ParseR8([]byte(r8Sample))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if m, err = DecodeR8(enc); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		class, method string
		line          int
		want          []R8Frame
	}{
		{"a.a", "onCreate", 3, []R8Frame{{"com.example.app.MainActivity", "onCreate", "MainActivity.kt", 22}}},
		{"a.a", "b", 5, []R8Frame{
			{"com.example.app.Checkout", "total", "Checkout.kt", 41},
			{"com.example.app.MainActivity", "pay", "MainActivity.kt", 60},
			{"com.example.app.MainActivity", "onClick", "MainActivity.kt", 33},
		}},
		{"a.a", "b", 6, nil},
		{"a.a", "c", 0, []R8Frame{{"com.example.app.MainActivity", "reset", "MainActivity.kt", 0}}},
		{"a.b", "a", 1, []R8Frame{{"com.example.app.Checkout", "count", "Checkout.kt", 9}}},
		{"z.z", "a", 1, nil},
		{"a.a", "b", 0, nil},
	} {
		if got := m.Retrace(c.class, c.method, c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s.%s:%d = %+v, want %+v", c.class, c.method, c.line, got, c.want)
		}
	}
}

func TestParseR8Refuses(t *testing.T) {
	for _, s := range []string{"", "not a mapping\n", "    1:1:void a() -> b\n"} {
		if _, err := ParseR8([]byte(s)); err == nil {
			t.Errorf("%q parsed", s)
		}
	}
}

func FuzzParseR8(f *testing.F) {
	f.Add([]byte(r8Sample), "a.a", "b", 5)
	f.Fuzz(func(t *testing.T, b []byte, class, method string, line int) {
		if m, err := ParseR8(b); err == nil {
			m.Retrace(class, method, line)
		}
	})
}
