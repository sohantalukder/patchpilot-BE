package flags

import "testing"

func TestParseVersion(t *testing.T) {
	for s, ok := range map[string]bool{
		"0.0.0": true, "1.2.3": true, "999999999.0.1": true,
		"1.2": true, "7": true, "1.2.3.4": false, "1.": false, ".1": false, "1..2": false, "01.2.3": false, "1.2.3-beta": false, "1.2.3+7": false,
		"v1.2.3": false, "1000000000.0.0": false, "": false, " 1.2.3": false,
	} {
		if _, got := parseVersion(s); got != ok {
			t.Errorf("parseVersion(%q) = %v", s, got)
		}
	}
}

func TestVersionCompareIsNumeric(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.10.0", "1.9.0", 1}, {"2.0.0", "10.0.0", -1}, {"1.2.3", "1.2.3", 0}, {"1.2.10", "1.2.9", 1}, {"1.2", "1.2.0", 0}, {"7", "7.0.0", 0}, {"7", "7.0.1", -1},
	} {
		a, _ := parseVersion(c.a)
		b, _ := parseVersion(c.b)
		if got := a.compare(b); got != c.want {
			t.Errorf("%s vs %s = %d", c.a, c.b, got)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	if c, ok := CompareVersions("1.2", "1.2.0"); !ok || c != 0 {
		t.Fatal("1.2 = 1.2.0")
	}
	if c, ok := CompareVersions("1.10.0", "1.9.9"); !ok || c != 1 {
		t.Fatal("1.10.0 > 1.9.9")
	}
	if _, ok := CompareVersions("1.2.0-beta", "1.2.0"); ok {
		t.Fatal("a prerelease is outside the subset")
	}
}
