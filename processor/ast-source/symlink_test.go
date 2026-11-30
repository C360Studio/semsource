package astsource

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/testutil"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// TestParseDirectory_ReadsNoLinkThatLeavesTheRoot: a link to a source file
// outside the watch path is skipped unread and counted once per pass; a link
// that stays inside is parsed under its own path; a watch path reached through
// a link is parsed.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestParseDirectory_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, via := testutil.SymlinkTree(t, "main.go", "sub/alias.go", "leak.go",
		[]byte("package main\n\nfunc Hello() {}\n"),
		[]byte("package main\n\n// Leak says "+testutil.OutsideMarker+".\nfunc Leak() {}\n"))
	logger, logs := testutil.NewLogRecorder()
	c := &Component{logger: logger}

	parse := func(dir string) []*semsourceast.ParseResult {
		t.Helper()
		parser, err := semsourceast.DefaultRegistry.CreateParser("go", entityid.Authority{Org: "acme", Platform: "test"}, "proj", dir)
		if err != nil {
			t.Fatalf("create parser: %v", err)
		}
		pw := &pathWatcher{
			root:     dir,
			parsers:  map[string]semsourceast.FileParser{"go": parser},
			routes:   map[string]string{".go": "go"},
			excludes: map[string]bool{},
		}
		results, err := c.parseDirectory(context.Background(), pw)
		if err != nil {
			t.Fatalf("parseDirectory(%s): %v", dir, err)
		}
		return results
	}
	paths := func(results []*semsourceast.ParseResult) []string {
		var got []string
		for _, r := range results {
			got = append(got, filepath.ToSlash(r.Path))
		}
		sort.Strings(got)
		return got
	}

	want := []string{"main.go", "sub/alias.go"}
	results := parse(root)
	if got := paths(results); !reflect.DeepEqual(got, want) {
		t.Errorf("parsed paths = %q, want %q", got, want)
	}
	testutil.AssertNothingFromOutside(t, results, "leak.go")
	if got := paths(parse(via)); !reflect.DeepEqual(got, want) {
		t.Errorf("parsed paths through a linked root = %q, want %q", got, want)
	}

	wantReports := []map[string]string{{"root": root, "skipped": "1"}, {"root": via, "skipped": "1"}}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, wantReports) {
		t.Errorf("skip reports = %v, want %v", got, wantReports)
	}
}

// TestParseFile_ResolvesNoNameFromALinkThatLeavesTheRoot: the Go package scan
// and the C definition index read sibling files to resolve calls. A link that
// leaves the root is skipped there too, so no call edge is aimed at an entity
// minted from it (whose ID would carry the link's file slug, "leak-go" or
// "leak-c") and its content is never read.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestParseFile_ResolvesNoNameFromALinkThatLeavesTheRoot(t *testing.T) {
	cases := []struct {
		lang, file, src, leak, leakSrc, leakSlug string
	}{
		{"go", "main.go", "package main\n\nfunc Hello() { Leak() }\n",
			"leak.go", "package main\n\n// Leak says " + testutil.OutsideMarker + ".\nfunc Leak() {}\n", "leak-go"},
		{"c", "main.c", "void secret(void);\n\nvoid hello(void) { secret(); }\n",
			"leak.c", "/* " + testutil.OutsideMarker + " */\nvoid secret(void) {}\n", "leak-c"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			root, _ := testutil.SymlinkTree(t, tc.file, "sub/alias"+filepath.Ext(tc.file), tc.leak, []byte(tc.src), []byte(tc.leakSrc))
			parser, err := semsourceast.DefaultRegistry.CreateParser(tc.lang, entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
			if err != nil {
				t.Fatalf("create parser: %v", err)
			}
			result, err := parser.ParseFile(context.Background(), filepath.Join(root, tc.file))
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			testutil.AssertNothingFromOutside(t, result, tc.leak)
			for _, tr := range result.AllTriples() {
				if obj, _ := tr.Object.(string); strings.Contains(obj, tc.leakSlug) || strings.Contains(tr.Subject, tc.leakSlug) {
					t.Errorf("triple aims at an entity minted from the outward link: %s %s %v", tr.Subject, tr.Predicate, tr.Object)
				}
			}
		})
	}
}
