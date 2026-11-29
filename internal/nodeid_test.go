package internal

import "testing"

func TestValidNodeID(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"4029:12345", true},
		// Layers inside an instance: I<instance>;<path in the component>, nested once per level.
		{"I33:1361;2381:13006", true},
		{"I33:1361;2381:13004;0:14317", true},
		{"4029-12345", false},
		{"I33:1361", false},
		{"33:1361;2381:13006", false},
		{"I33:1361;", false},
		{"I33:1361;2381-13006", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ValidNodeID(c.id); got != c.want {
			t.Errorf("ValidNodeID(%q) = %v, want %v", c.id, got, c.want)
		}
	}
}
