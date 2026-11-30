package cfgfile_test

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/c360studio/semsource/handler"
	cfgfile "github.com/c360studio/semsource/handler/cfgfile"
	"github.com/c360studio/semsource/internal/testutil"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIngest_ReadsNoLinkThatLeavesTheRoot: a link to a manifest outside the
// root is skipped unread and counted once, in both walks; a link that stays
// inside is read under its own path; a root reached through a link is
// ingested.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestIngest_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, via := testutil.SymlinkTree(t, "go.mod", "sub/go.mod", "leak/go.mod",
		[]byte("module example.com/app\n\ngo 1.21\n"),
		[]byte("module example.com/"+testutil.OutsideMarker+"\n\ngo 1.21\n"))
	logs := testutil.CaptureDefaultLog(t)
	h := cfgfile.New(nil)

	ingest := func(path string) []*handler.EntityState {
		t.Helper()
		states, err := h.IngestEntityStates(context.Background(), &stubSourceConfig{sourceType: "config", path: path}, testAuthority("acme"))
		if err != nil {
			t.Fatalf("IngestEntityStates(%s): %v", path, err)
		}
		return states
	}

	states := ingest(root)
	if got, want := configFilePaths(t, root, states), []string{"go.mod", "sub/go.mod"}; !reflect.DeepEqual(got, want) {
		t.Errorf("manifest paths = %q, want %q", got, want)
	}
	testutil.AssertNothingFromOutside(t, states, "leak/go.mod")

	if got, want := configFilePaths(t, via, ingest(via)), []string{"go.mod", "sub/go.mod"}; !reflect.DeepEqual(got, want) {
		t.Errorf("manifest paths through a linked root = %q, want %q", got, want)
	}

	raw, err := h.Ingest(context.Background(), &stubSourceConfig{sourceType: "config", path: root})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	testutil.AssertNothingFromOutside(t, raw, "leak/go.mod")

	want := []map[string]string{
		{"root": root, "skipped": "1"}, {"root": via, "skipped": "1"}, {"root": root, "skipped": "1"},
	}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, want) {
		t.Errorf("skip reports = %v, want %v", got, want)
	}
}

// configFilePaths returns the distinct manifest paths the states carry,
// relative to root and sorted.
func configFilePaths(t *testing.T, root string, states []*handler.EntityState) []string {
	t.Helper()
	seen := map[string]bool{}
	for _, st := range states {
		for _, tr := range st.Triples {
			fp, ok := tr.Object.(string)
			if !ok || tr.Predicate != source.ConfigFilePath {
				continue
			}
			if filepath.IsAbs(fp) {
				rel, err := filepath.Rel(root, fp)
				if err != nil {
					t.Fatal(err)
				}
				fp = rel
			}
			seen[filepath.ToSlash(fp)] = true
		}
	}
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}
