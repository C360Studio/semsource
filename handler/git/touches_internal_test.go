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

// TestParseGitLog_RefusesWhatItCannotFrame: the walk's output is parsed by
// position, and anything that is not a header, a raw status token or the path
// after one is an error, never skipped or guessed (#525 review).
//
// spec: entity-publish-integrity / A git commit entity states only the files it changed, within a bounded path count and size
func TestParseGitLog_RefusesWhatItCannotFrame(t *testing.T) {
	const header = "COMMIT 0123456789012345678901234567890123456789\x00Ann\x00ann@example.com\x00subject\x00"
	const status = ":100644 100644 1111111111111111111111111111111111111111 2222222222222222222222222222222222222222 M\x00"

	recs, err := parseGitLog(header + "\n" + status + " a b \x00" + status + "c\x00" + header)
	if err != nil {
		t.Fatalf("well-framed output: %v", err)
	}
	if len(recs) != 2 || len(recs[0].files) != 2 || recs[0].files[0] != " a b " || recs[0].files[1] != "c" || len(recs[1].files) != 0 {
		t.Fatalf("well-framed output parsed as %+v, want two commits, the first touching [\" a b \" \"c\"]", recs)
	}
	if recs[0].sha != "0123456789012345678901234567890123456789" || recs[0].authorFull != "Ann <ann@example.com>" || recs[0].subject != "subject" {
		t.Errorf("header parsed as sha %q author %q subject %q", recs[0].sha, recs[0].authorFull, recs[0].subject)
	}

	for name, out := range map[string]string{
		"an unknown record after a header":   header + "garbage\x00",
		"a colon token that is not a status": header + "\n:bogus\x00path\x00",
		"a status with no path":              header + "\n" + strings.TrimSuffix(status, "\x00"),
		"a truncated header":                 "COMMIT 0123\x00Ann\x00",
	} {
		if recs, err := parseGitLog(out); err == nil {
			t.Errorf("%s: parsed as %+v, want an error", name, recs)
		}
	}
}
