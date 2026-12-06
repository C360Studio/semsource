package astsource

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// importerWalkFixture is the #588 shape reduced: graph imports message (in
// use.go, removable) and declares Graphable; two message test files declare
// types with methods, so both need importers; zmarker is reached only by
// importer discovery.
var importerWalkFixture = map[string]string{
	"go.mod":             "module example.com/app\n",
	"message/triple.go":  "package message\ntype Triple struct{}\n",
	"message/a_test.go":  "package message\ntype helper struct{}\nfunc (helper) Name() string { return \"\" }\n",
	"graph/graphable.go": "package graph\ntype Graphable interface { EntityID() string }\n",
	"graph/use.go":       "package graph\nimport \"example.com/app/message\"\nvar _ message.Triple\n",
	"message/storable_test.go": "package message\ntype TestStoredEntity struct{}\n" +
		"func (t *TestStoredEntity) EntityID() string { return \"\" }\n",
	"zmarker/z.go": "package zmarker\n",
}

// newImporterWalk builds a component over the fixture with the real Go
// parser, whose directory admission counts importer discoveries (each admits
// zmarker once; nothing else consults it).
func newImporterWalk(t *testing.T) (*Component, *pathWatcher, string, *atomic.Int64) {
	t.Helper()
	root := t.TempDir()
	for rel, src := range importerWalkFixture {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var logBuf bytes.Buffer
	c := &Component{
		config:    Config{WatchPaths: []WatchPathConfig{{Path: root, Org: "acme", Project: "proj", Languages: []string{"go"}}}},
		authority: entityid.Authority{Org: "acme", Platform: "test"},
		logger:    slog.New(slog.NewTextHandler(&logBuf, nil)),
	}
	if err := c.initializeWatchers(); err != nil {
		t.Fatalf("initializeWatchers: %v", err)
	}
	pw := c.watchers[0]
	gp, ok := pw.parsers["go"].(*golang.Parser)
	if !ok {
		t.Fatalf("go parser is %T", pw.parsers["go"])
	}
	var n atomic.Int64
	gp.SetDirAdmission(func(dir string) bool {
		if dir == "zmarker" {
			n.Add(1)
		}
		return true
	})
	return c, pw, root, &n
}

// graphableID is the oracle: Graphable's definition ID, built against the
// file declaring it under the component's authority.
var graphableID = semsourceast.NewCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj",
	semsourceast.TypeInterface, "Graphable", "graph/graphable.go").ID

// storedHasGraphable reports whether TestStoredEntity's implements, among
// results, names graphableID.
func storedHasGraphable(results []*semsourceast.ParseResult) bool {
	for _, r := range results {
		for _, e := range r.Entities {
			if e.Name != "TestStoredEntity" {
				continue
			}
			if slices.Contains(e.Implements, graphableID) {
				return true
			}
		}
	}
	return false
}

// TestParseDirectory_SharesImporterDiscovery — the component's seed/sweep
// walk discovers a module's importers once for all its qualifying files
// (go-test-implementers D5), finds the reverse-importer edge, and after the
// importing package drops its import the next sweep omits it.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_SharesImporterDiscovery(t *testing.T) {
	c, pw, root, n := newImporterWalk(t)
	results, err := c.parseDirectory(context.Background(), pw)
	if err != nil {
		t.Fatal(err)
	}
	if !storedHasGraphable(results) {
		t.Fatal("sweep: TestStoredEntity lacks its Graphable edge")
	}
	if got := n.Load(); got != 1 {
		t.Errorf("discoveries in one sweep with two qualifying files = %d, want 1", got)
	}
	if err := os.Remove(filepath.Join(root, "graph/use.go")); err != nil {
		t.Fatal(err)
	}
	results, err = c.parseDirectory(context.Background(), pw)
	if err != nil {
		t.Fatal(err)
	}
	if storedHasGraphable(results) {
		t.Error("next sweep after the import removal still carries TestStoredEntity -> Graphable")
	}
	if got := n.Load(); got != 2 {
		t.Errorf("discoveries after two sweeps = %d, want 2", got)
	}
}

// TestParseDirectory_WatchParseMidSweepSeesCurrentImporters — the judge's
// interleaving (PR #589, comment 7460893781) through the component: the sweep
// pauses between files after discovery, the import is removed, and a watch
// parse (parseFileWithWatcher, no walk scope) omits the edge while the sweep
// keeps its snapshot. Channels order every step; no sleeps.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_WatchParseMidSweepSeesCurrentImporters(t *testing.T) {
	c, pw, root, _ := newImporterWalk(t)
	paused := make(chan struct{})
	resume := make(chan struct{})
	pauseAt := filepath.Join(root, "message/a_test.go")
	pw.walkFileDone = func(path string) {
		if path == pauseAt {
			close(paused)
			<-resume
		}
	}
	type sweepResult struct {
		results []*semsourceast.ParseResult
		err     error
	}
	done := make(chan sweepResult, 1)
	go func() {
		r, err := c.parseDirectory(context.Background(), pw)
		done <- sweepResult{r, err}
	}()

	<-paused
	if err := os.Remove(filepath.Join(root, "graph/use.go")); err != nil {
		t.Fatal(err)
	}
	watch, err := c.parseFileWithWatcher(context.Background(), pw, filepath.Join(root, "message/storable_test.go"))
	if err != nil || watch == nil {
		t.Fatalf("watch parse: %v, %v", watch, err)
	}
	if storedHasGraphable([]*semsourceast.ParseResult{watch}) {
		t.Error("watch parse mid-sweep carries TestStoredEntity -> Graphable after the import was removed")
	}
	close(resume)

	s := <-done
	if s.err != nil {
		t.Fatal(s.err)
	}
	if !storedHasGraphable(s.results) {
		t.Error("the sweep lost its snapshot: TestStoredEntity lacks its Graphable edge")
	}
}
