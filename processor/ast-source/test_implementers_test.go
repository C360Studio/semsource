package astsource

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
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
	writeTree(t, root, importerWalkFixture)
	c, pw, gp := newGoComponent(t, root)
	var n atomic.Int64
	gp.SetDirAdmission(func(dir string) bool {
		if dir == "zmarker" {
			n.Add(1)
		}
		return pw.admitsDir(dir)
	})
	return c, pw, root, &n
}

// newGoComponent builds a default component over root (Go only) and returns
// its path watcher and Go parser, with the component's own admission rules.
func newGoComponent(t *testing.T, root string, excludes ...string) (*Component, *pathWatcher, *golang.Parser) {
	t.Helper()
	var logBuf bytes.Buffer
	c := &Component{
		config:    Config{WatchPaths: []WatchPathConfig{{Path: root, Org: "acme", Project: "proj", Languages: []string{"go"}, Excludes: excludes}}},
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
	return c, pw, gp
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

// TestParseDirectory_ImporterDiscoveryFollowsD2 — review round 1 finding 3
// through the default component: its admission decides testdata and `_`
// directories (admitted here), vendor and hidden directories are never
// searched even though the component's callback admits vendor, a genuine
// nested module is another module, and graph's go.mod link out of the root
// does not split graph from the root module. Literal oracle: exactly these
// four interface IDs on TestStoredEntity.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_ImporterDiscoveryFollowsD2(t *testing.T) {
	named := func(pkg string) string {
		return "package " + pkg + "\nimport \"example.com/app/message\"\nvar _ message.Triple\n" +
			"type Named interface { EntityID() string }\n"
	}
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":            "module example.com/app\n",
		"message/triple.go": "package message\ntype Triple struct{}\ntype Storable interface { EntityID() string }\n",
		"message/storable_test.go": "package message\ntype TestStoredEntity struct{}\n" +
			"func (t *TestStoredEntity) EntityID() string { return \"\" }\n",
		"graph/graphable.go":            "package graph\nimport \"example.com/app/message\"\nvar _ message.Triple\ntype Graphable interface { EntityID() string }\n",
		"testdata/td/td.go":             named("td"),
		"_under/u.go":                   named("u"),
		"vendor/example.com/lib/lib.go": named("lib"),
		".hidden/h.go":                  named("h"),
		"nested/go.mod":                 "module example.com/app/nested\n",
		"nested/n.go":                   named("n"),
	})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "go.mod"), []byte("module example.com/elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "go.mod"), filepath.Join(root, "graph", "go.mod")); err != nil {
		t.Fatal(err)
	}
	c, pw, _ := newGoComponent(t, root)
	results, err := c.parseDirectory(context.Background(), pw)
	if err != nil {
		t.Fatal(err)
	}
	id := func(name, file string) string {
		return semsourceast.NewCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj",
			semsourceast.TypeInterface, name, file).ID
	}
	want := []string{
		id("Graphable", "graph/graphable.go"),
		id("Storable", "message/triple.go"),
		id("Named", "testdata/td/td.go"),
		id("Named", "_under/u.go"),
	}
	sort.Strings(want)
	var got []string
	for _, r := range results {
		for _, e := range r.Entities {
			if e.Name == "TestStoredEntity" {
				got = append(got, e.Implements...)
			}
		}
	}
	sort.Strings(got)
	if !slices.Equal(got, want) {
		t.Errorf("TestStoredEntity implements =\n%v\nwant\n%v", got, want)
	}
}

// TestParseDirectory_ImporterDiscoveryHonorsCancellation — review round 1
// finding 4 through the component's sweep: canceled when discovery admits its
// first directory, the walk admits no further directory and the sweep fails
// with the cancellation.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_ImporterDiscoveryHonorsCancellation(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, importerWalkFixture)
	writeTree(t, root, map[string]string{"aaa/a.go": "package aaa\n"})
	c, pw, gp := newGoComponent(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var fired atomic.Bool
	var after atomic.Int64
	gp.SetDirAdmission(func(dir string) bool {
		if fired.Load() {
			after.Add(1)
		}
		if dir == "aaa" && !fired.Load() {
			fired.Store(true)
			cancel()
		}
		return pw.admitsDir(dir)
	})
	if _, err := c.parseDirectory(ctx, pw); !errors.Is(err, context.Canceled) {
		t.Errorf("sweep err = %v, want context.Canceled", err)
	}
	if !fired.Load() {
		t.Fatal("discovery never admitted aaa: the cancellation did not happen inside it")
	}
	if n := after.Load(); n != 0 {
		t.Errorf("discovery admitted %d directories after the cancellation, want 0", n)
	}
}

// appModuleFiles is the message/graph shape as a module at prefix.
func appModuleFiles(prefix, path string) map[string]string {
	return map[string]string{
		prefix + "/go.mod":            "module " + path + "\n",
		prefix + "/message/triple.go": "package message\ntype Triple struct{}\n",
		prefix + "/message/storable_test.go": "package message\ntype TestStoredEntity struct{}\n" +
			"func (t *TestStoredEntity) EntityID() string { return \"\" }\n",
		prefix + "/graph/graphable.go": "package graph\nimport \"" + path + "/message\"\nvar _ message.Triple\n" +
			"type Graphable interface { EntityID() string }\n",
	}
}

// storedHasModuleGraphable reports whether module prefix's TestStoredEntity
// names that module's Graphable.
func storedHasModuleGraphable(results []*semsourceast.ParseResult, prefix string) bool {
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	stored := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeStruct, "TestStoredEntity",
		prefix+"/message/storable_test.go").ID
	iface := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeInterface, "Graphable",
		prefix+"/graph/graphable.go").ID
	for _, r := range results {
		for _, e := range r.Entities {
			if e.ID == stored && slices.Contains(e.Implements, iface) {
				return true
			}
		}
	}
	return false
}

// TestParseDirectory_DiscoveryStartsOnlyInAdmittedModules — review round 2
// finding 3 through the default component. An ordinary nested module keeps
// the edge; a module under vendor/ (which the component's walk parses) gets
// none; a module under a configured exclude (excluded/), parsed by a watch
// event, gets none.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_DiscoveryStartsOnlyInAdmittedModules(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, appModuleFiles("mod", "example.com/mod"))
	writeTree(t, root, appModuleFiles("vendor/example.com/app", "example.com/app"))
	writeTree(t, root, appModuleFiles("excluded/app", "example.com/excluded"))
	c, pw, _ := newGoComponent(t, root, "excluded")
	results, err := c.parseDirectory(context.Background(), pw)
	if err != nil {
		t.Fatal(err)
	}
	if !storedHasModuleGraphable(results, "mod") {
		t.Error("mod (ordinary nested module): TestStoredEntity lacks its Graphable edge")
	}
	if storedHasModuleGraphable(results, "vendor/example.com/app") {
		t.Error("vendor/example.com/app: TestStoredEntity -> Graphable emitted")
	}
	watch, err := c.parseFileWithWatcher(context.Background(), pw, filepath.Join(root, "excluded/app/message/storable_test.go"))
	if err != nil || watch == nil {
		t.Fatalf("watch parse: %v, %v", watch, err)
	}
	if storedHasModuleGraphable([]*semsourceast.ParseResult{watch}, "excluded/app") {
		t.Error("excluded/app: TestStoredEntity -> Graphable emitted")
	}
}

// TestParseDirectory_CancellationInFinalCallback — review round 2 finding 4
// through the component's sweep: canceled in the admission of the lexically
// last directory, the sweep still fails with the cancellation. A guard, not a
// reproduction: the sweep walks the same entries as discovery, so its own
// per-entry check would stop it even without the fix; the parser-level
// TestGoParser_CancellationInFinalCallback is the reproduction.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestParseDirectory_CancellationInFinalCallback(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, importerWalkFixture)
	// Empty, so it is the walk's last entry (a file in it would come later).
	if err := os.Mkdir(filepath.Join(root, "zzz_last"), 0o755); err != nil {
		t.Fatal(err)
	}
	c, pw, gp := newGoComponent(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var fired atomic.Bool
	gp.SetDirAdmission(func(dir string) bool {
		if dir == "zzz_last" && !fired.Load() {
			fired.Store(true)
			cancel()
		}
		return pw.admitsDir(dir)
	})
	if _, err := c.parseDirectory(ctx, pw); !errors.Is(err, context.Canceled) {
		t.Errorf("sweep err = %v, want context.Canceled", err)
	}
	if !fired.Load() {
		t.Fatal("discovery never reached zzz_last")
	}
}
