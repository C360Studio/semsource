package doc_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIngestEntityStates_DefaultExcludesPlanningDocs pins search-ranking-and-reach
// D3: OpenSpec changes (active AND archived — the graded re-run showed even
// active proposals outrank the README for product questions) and node_modules
// never enter the docs corpus; canonical docs incl. docs/adr and the OpenSpec
// capability specs (#640) stay indexed.
//
// This exercises IngestEntityStates because that is the path doc-source runs in
// production; the RawEntity path this test used to drive had no production
// callers and was deleted.
//
// spec: retrieval-ranking / Canonical docs outrank archived planning artifacts
func TestIngestEntityStates_DefaultExcludesPlanningDocs(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Canonical\n")
	write("docs/adr/0001-decision.md", "# ADR\n")
	write("openspec/changes/active-change/proposal.md", "# Active Proposal\n")
	write("openspec/changes/archive/2026-01-01-old/proposal.md", "# Archived Proposal\n")
	write("openspec/specs/cap/spec.md", "# Spec\n")
	write("ui/node_modules/pkg/README.md", "# Vendored\n")

	h, _ := docsHandler(t)
	states, err := h.IngestEntityStates(
		context.Background(),
		sourceConfig{typ: "docs", path: root},
		testAuthority("acme"),
	)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	paths := map[string]bool{}
	for _, st := range states {
		for _, tr := range st.Triples {
			if tr.Predicate == source.DocFilePath {
				if fp, ok := tr.Object.(string); ok {
					paths[filepath.ToSlash(fp)] = true
				}
			}
		}
	}
	for _, want := range []string{
		"README.md",
		"docs/adr/0001-decision.md",
		"openspec/specs/cap/spec.md",
	} {
		if !paths[want] {
			t.Errorf("expected %s in corpus; got %v", want, paths)
		}
	}
	for _, banned := range []string{
		"openspec/changes/active-change/proposal.md",
		"openspec/changes/archive/2026-01-01-old/proposal.md",
		"ui/node_modules/pkg/README.md",
	} {
		if paths[banned] {
			t.Errorf("excluded path %s entered the corpus", banned)
		}
	}
}

// TestWatch_DropsOpenSpecChanges pins that the watch keeps the corpus the walk
// builds: an edit under openspec/changes publishes nothing, while an edit to a
// capability spec does. One debounce tick may flush the proposal and the spec
// in either order, so the spec is edited a second time after its first event:
// the proposal was flushed no later than that first event, and one watcher
// sends in order, so reaching the second spec event without seeing the
// proposal means the watcher dropped it.
//
// spec: retrieval-ranking / Canonical docs outrank archived planning artifacts
func TestWatch_DropsOpenSpecChanges(t *testing.T) {
	root := t.TempDir()
	changes := filepath.Join(root, "openspec", "changes", "c")
	specs := filepath.Join(root, "openspec", "specs", "cap")
	for _, dir := range []string{changes, specs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	h, _ := docsHandler(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	events, err := h.Watch(ctx, sourceConfig{typ: "docs", path: root, watch: true})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}

	untilSpec := func() {
		t.Helper()
		for {
			select {
			case ev := <-events:
				rel, _ := filepath.Rel(root, ev.Path)
				switch filepath.ToSlash(rel) {
				case "openspec/changes/c/proposal.md":
					t.Fatalf("watch published an OpenSpec change: %s", ev.Path)
				case "openspec/specs/cap/spec.md":
					return
				}
			case <-ctx.Done():
				t.Fatal("no watch event for the capability spec")
			}
		}
	}

	writeMD(t, changes, "proposal.md", "# Proposal\n")
	writeMD(t, specs, "spec.md", "# Spec\n")
	untilSpec()
	writeMD(t, specs, "spec.md", "# Spec\n\nEdited.\n")
	untilSpec()
}
