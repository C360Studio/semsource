package ast

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/testutil"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// TestParseDirectory_ReadsNoLinkThatLeavesTheRoot: every parser's directory
// walk (ParseDirectory, or this package's fallback walk for a parser without
// one, as for C) skips a link to a file outside the root unread and reports it
// once, parses a link that stays inside under its own path, and parses a root
// reached through a link.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestParseDirectory_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	marker := testutil.OutsideMarker
	cases := []struct {
		lang, regular, alias, leak, src, leakSrc string
	}{
		{"go", "main.go", "sub/alias.go", "leak.go",
			"package main\n\nfunc Hello() {}\n", "package main\n\n// Leak says " + marker + ".\nfunc Leak() {}\n"},
		{"java", "Main.java", "sub/Alias.java", "Leak.java",
			"class Main {}\n", "/** " + marker + " */\nclass Leak {}\n"},
		{"python", "main.py", "sub/alias.py", "leak.py",
			"def hello():\n    pass\n", "def leak():\n    \"\"\"" + marker + "\"\"\"\n"},
		{"svelte", "App.svelte", "sub/Alias.svelte", "Leak.svelte",
			"<script>\n  let a = 1;\n</script>\n", "<script>\n  // " + marker + "\n  let leak = 1;\n</script>\n"},
		{"typescript", "main.ts", "sub/alias.ts", "leak.ts",
			"export function hello() {}\n", "/** " + marker + " */\nexport function leak() {}\n"},
		{"c", "main.c", "sub/alias.c", "leak.c",
			"void hello(void) {}\n", "/* " + marker + " */\nvoid leak(void) {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			root, via := testutil.SymlinkTree(t, tc.regular, tc.alias, tc.leak, []byte(tc.src), []byte(tc.leakSrc))
			logs := testutil.CaptureDefaultLog(t)
			parse := func(dir string) []*semsourceast.ParseResult {
				t.Helper()
				parser, err := semsourceast.DefaultRegistry.CreateParser(tc.lang, entityid.Authority{Org: "acme", Platform: "test"}, "proj", dir)
				if err != nil {
					t.Fatalf("create parser: %v", err)
				}
				results, err := parseDirectory(context.Background(), parser, tc.lang, dir)
				if err != nil {
					t.Fatalf("parseDirectory(%s): %v", dir, err)
				}
				return results
			}

			results := parse(root)
			want := []string{tc.regular, tc.alias}
			sort.Strings(want)
			if got := resultPaths(t, root, results); !reflect.DeepEqual(got, want) {
				t.Errorf("parsed paths = %q, want %q", got, want)
			}
			testutil.AssertNothingFromOutside(t, results, tc.leak)
			if got := resultPaths(t, via, parse(via)); !reflect.DeepEqual(got, want) {
				t.Errorf("parsed paths through a linked root = %q, want %q", got, want)
			}

			wantReports := []map[string]string{{"root": root, "skipped": "1"}, {"root": via, "skipped": "1"}}
			if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, wantReports) {
				t.Errorf("skip reports = %v, want %v", got, wantReports)
			}
		})
	}
}

// resultPaths returns the parsed file paths relative to root, sorted.
func resultPaths(t *testing.T, root string, results []*semsourceast.ParseResult) []string {
	t.Helper()
	var got []string
	for _, r := range results {
		p := r.Path
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				t.Fatal(err)
			}
			p = rel
		}
		got = append(got, filepath.ToSlash(p))
	}
	sort.Strings(got)
	return got
}
