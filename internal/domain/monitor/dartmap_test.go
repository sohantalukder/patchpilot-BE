package monitor

import "testing"

func TestDartMap(t *testing.T) {
	m, err := ParseDartMap([]byte(`["CheckoutError","ab","submitOrder","cd"]`))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Rename("ab"); got != "CheckoutError" {
		t.Errorf("type = %q", got)
	}
	if got := m.Rename("ab.cd"); got != "CheckoutError.submitOrder" {
		t.Errorf("method = %q", got)
	}
	if got := m.Rename("Zz.cd"); got != "Zz.submitOrder" {
		t.Errorf("partly known = %q", got)
	}
	data, _ := m.Encode()
	if back, err := DecodeDartMap(data); err != nil || back["cd"] != "submitOrder" {
		t.Errorf("round trip = %v, %v", back, err)
	}
	for _, bad := range []string{`{}`, `[]`, `["a"]`, `["a",""]`, `[1,2]`} {
		if _, err := ParseDartMap([]byte(bad)); err == nil {
			t.Errorf("%s parsed", bad)
		}
	}
}
