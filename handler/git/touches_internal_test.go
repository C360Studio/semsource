package git

import (
	"strings"
	"testing"
)

// TestTouchedPaths_Bounds: the byte bound is checked on summed path text,
// which no file on disk can reach with fewer than 1,000 names, so it is
// driven here with synthetic paths. Equality is within bounds.
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestTouchedPaths_Bounds(t *testing.T) {
	paths := func(count, size int) []string {
		out := make([]string, count)
		for i := range out {
			out[i] = strings.Repeat("p", size)
		}
		return out
	}
	// 512 x 512 = 262,144 bytes: exactly the byte bound.
	atBytes := paths(512, 512)
	overBytes := paths(512, 512)
	overBytes[0] += "x" // 262,145 bytes

	cases := []struct {
		name        string
		files       []string
		shallow     bool
		wantKept    int
		wantOmitted string
	}{
		{"exactly 262,144 bytes keeps all", atBytes, false, 512, ""},
		{"262,145 bytes is over", overBytes, false, 0, "over-limit"},
		{"exactly 1,000 paths keeps all", paths(1000, 1), false, 1000, ""},
		{"1,001 paths is over", paths(1001, 1), false, 0, "over-limit"},
		{"shallow boundary within bounds", paths(1, 1), true, 0, "shallow-boundary"},
		{"shallow boundary wins over size", paths(1001, 1), true, 0, "shallow-boundary"},
		{"no paths, no marker", nil, false, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kept, omitted := touchedPaths(tc.files, tc.shallow)
			if len(kept) != tc.wantKept || omitted != tc.wantOmitted {
				t.Errorf("touchedPaths = %d paths, %q; want %d, %q", len(kept), omitted, tc.wantKept, tc.wantOmitted)
			}
		})
	}
}
