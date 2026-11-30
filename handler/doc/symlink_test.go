package doc_test

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/testutil"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIngestEntityStates_ReadsNoLinkThatLeavesTheRoot: a link to a document
// outside the root is skipped unread and counted once; a link that stays
// inside is read under its own path; a root reached through a link is
// ingested.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestIngestEntityStates_ReadsNoLinkThatLeavesTheRoot(t *testing.T) {
	root, via := testutil.SymlinkTree(t, "guide.md", "alias.md", "leak.md",
		[]byte("# Guide\n\nguide body\n"), []byte(testutil.OutsideMarker))
	logs := testutil.CaptureDefaultLog(t)
	h, store := docsHandler(t)

	ingest := func(path string) []*handler.EntityState {
		t.Helper()
		states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "docs", path: path}, testAuthority("acme"))
		if err != nil {
			t.Fatalf("IngestEntityStates(%s): %v", path, err)
		}
		return states
	}

	states := ingest(root)
	if got, want := docFilePaths(states), []string{"alias.md", "guide.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("doc paths = %q, want %q", got, want)
	}
	testutil.AssertNothingFromOutside(t, states, "leak.md")
	store.mu.Lock()
	for key, body := range store.data {
		if string(body) == testutil.OutsideMarker {
			t.Errorf("body store holds the outside document under %q", key)
		}
	}
	store.mu.Unlock()

	if got, want := docFilePaths(ingest(via)), []string{"alias.md", "guide.md"}; !reflect.DeepEqual(got, want) {
		t.Errorf("doc paths through a linked root = %q, want %q", got, want)
	}

	want := []map[string]string{{"root": root, "skipped": "1"}, {"root": via, "skipped": "1"}}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, want) {
		t.Errorf("skip reports = %v, want %v", got, want)
	}
}

// docFilePaths returns the distinct doc file paths the states carry, sorted.
func docFilePaths(states []*handler.EntityState) []string {
	seen := map[string]bool{}
	for _, st := range states {
		for _, tr := range st.Triples {
			if fp, ok := tr.Object.(string); ok && tr.Predicate == source.DocFilePath {
				seen[filepath.ToSlash(fp)] = true
			}
		}
	}
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}
