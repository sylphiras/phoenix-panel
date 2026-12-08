package hashids

import "testing"

// Vectors generated with hashids/hashids 5.x as installed by Pterodactyl.
func TestMatchesPHP(t *testing.T) {
	cases := []struct {
		salt string
		min  int
		in   []uint64
		want string
	}{
		{"", 8, []uint64{1}, "olejRejN"},
		{"", 8, []uint64{2}, "pmbk5ezJ"},
		{"", 8, []uint64{14}, "xkazYeJ0"},
		{"", 8, []uint64{100}, "jneg56bw"},
		{"", 8, []uint64{12345}, "lej0gWbj"},
		{"", 8, []uint64{999999999}, "dwKjJZO1"},
		{"", 8, []uint64{1, 2, 3}, "bo2fXhVa"},
		{"somesalt", 8, []uint64{1}, "9q6QWlAk"},
		{"somesalt", 8, []uint64{14}, "M58aM8vY"},
		{"somesalt", 8, []uint64{12345}, "q6QpwE2A"},
		{"somesalt", 8, []uint64{999999999}, "2rkxYDQE"},
		{"somesalt", 8, []uint64{1, 2, 3}, "6PWUqI32"},
		{"", 0, []uint64{1}, "jR"},
		{"", 0, []uint64{100}, "g56"},
		{"", 0, []uint64{1, 2, 3}, "o2fXhV"},
	}
	for _, c := range cases {
		h := New(c.salt, c.min, "")
		if got := h.Encode(c.in...); got != c.want {
			t.Errorf("Encode(%q,%d,%v) = %q, want %q", c.salt, c.min, c.in, got, c.want)
		}
		got := h.Decode(c.want)
		if len(got) != len(c.in) {
			t.Fatalf("Decode(%q) = %v", c.want, got)
		}
		for i := range got {
			if got[i] != c.in[i] {
				t.Errorf("Decode(%q) = %v, want %v", c.want, got, c.in)
			}
		}
	}
	if got := New("", 8, "").Decode("olejRejX"); got != nil {
		t.Errorf("tampered hash decoded to %v", got)
	}
}
