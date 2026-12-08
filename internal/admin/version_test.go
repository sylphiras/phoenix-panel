package admin

import "testing"

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.1.0", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v1.0.0", "v0.9.9", false},
		{"v0.1.0-3-gabc123", "v0.1.1", true},
		{"dev", "v1.0.0", false},
		{"abc1234-dirty", "v1.0.0", false},
		{"v0.9.0", "v0.10.0", true},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
