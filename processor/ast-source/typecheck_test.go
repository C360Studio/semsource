package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// aliasPackage is a two-file package whose b.go never changes while a.go
// retargets the alias b.go's call goes through (go-type-checked-uses-trial D6).
const (
	aliasA = `package tc

type A struct{}

func (A) Run() {}

type B struct{}

func (B) Run() {}

type Client = A
`
	aliasB = "package tc\n\nfunc use(c Client) { c.Run() }\n"
)

func newGoWatchFixture(t *testing.T) *foldFixture {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	root := t.TempDir()
	f := &foldFixture{t: t, root: root, client: &recordingClient{}}
	f.write("go.mod", "module example.com/tc\n\ngo 1.22\n")
	f.write("a.go", aliasA)
	f.write("b.go", aliasB)

	auth := entityid.Authority{Org: "acme", Platform: "test"}
	parser, err := semsourceast.DefaultRegistry.CreateParser("go", auth, "proj", root)
	if err != nil {
		t.Fatalf("create parser: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	pub, err := entitypub.New(f.client, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	f.ctx = ctx
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })

	f.pw = &pathWatcher{
		root:         root,
		scopedSystem: "proj",
		owner:        "ast-source",
		config:       WatchPathConfig{Org: "acme", Project: "proj"},
		parsers:      map[string]semsourceast.FileParser{"go": parser},
		routes:       map[string]string{".go": "go"},
		excludes:     map[string]bool{},
	}
	f.c = &Component{
		authority:  auth,
		logger:     logger,
		bodyStore:  newFakeStore(),
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		fileHashes: make(map[string]string),
		watchers:   []*pathWatcher{f.pw},
	}
	return f
}

// objects is every object published for subject and predicate since the
// recorder was last reset.
func (f *foldFixture) objects(subject, predicate string) []string {
	f.t.Helper()
	f.client.mu.Lock()
	msgs := slices.Clone(f.client.msgs)
	f.client.mu.Unlock()
	var out []string
	for _, m := range msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			f.t.Fatalf("decode published message: %v", err)
		}
		walkTriples(v, func(s, p string, o any) {
			if s == subject && p == predicate {
				if str, ok := o.(string); ok {
					out = append(out, str)
				}
			}
		})
	}
	return out
}

func goID(kind semsourceast.CodeEntityType, name, file string) string {
	return semsourceast.NewCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj", kind, name, file).ID
}

func goMethodID(recv, name, file string) string {
	return semsourceast.NewScopedCodeEntity(entityid.Authority{Org: "acme", Platform: "test"}, "golang", "proj",
		semsourceast.TypeMethod, []string{recv}, name, file).ID
}

// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchAliasRetargetRepublishesUnchangedSibling(t *testing.T) {
	f := newGoWatchFixture(t)
	use := goID(semsourceast.TypeFunction, "use", "b.go")
	aRun, bRun := goMethodID("A", "Run", "a.go"), goMethodID("B", "Run", "a.go")

	f.seed()
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Contains(got, aRun) || slices.Contains(got, bRun) {
		t.Fatalf("seed: use calls %v, want A.Run only", got)
	}
	if got := f.objects(use, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderChecked}) {
		t.Fatalf("seed: use provider %v, want checked", got)
	}

	f.reset()
	f.write("a.go", strings.Replace(aliasA, "type Client = A", "type Client = B", 1))
	f.watchModify("a.go")
	f.settle()

	got := f.objects(use, semsourceast.CodeCalls)
	if slices.Contains(got, aRun) || !slices.Contains(got, bRun) {
		t.Errorf("after retarget: unchanged b.go's use calls %v, want B.Run and no A.Run", got)
	}
}

// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchFailedRecheckRestoresHandEdgesAcrossPackage(t *testing.T) {
	f := newGoWatchFixture(t)
	use := goID(semsourceast.TypeFunction, "use", "b.go")
	aRun := goMethodID("A", "Run", "a.go")
	f.seed()
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Contains(got, aRun) {
		t.Fatalf("seed: use calls %v, want the checked A.Run", got)
	}

	// The hand pass alone, for the oracle of what b.go publishes on fallback.
	hand, err := f.pw.parsers["go"].ParseFile(f.ctx, f.root+"/b.go")
	if err != nil {
		t.Fatal(err)
	}
	var handCalls []string
	for _, e := range hand.Entities {
		if e.ID == use {
			handCalls = e.Calls
		}
	}

	f.reset()
	f.write("a.go", aliasA+"\nfunc broken() int { return undefinedName }\n")
	f.watchModify("a.go")
	f.settle()

	if got := f.objects(use, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderHand}) {
		t.Errorf("b.go's use provider %v, want hand after the package stopped checking", got)
	}
	if got := f.objects(use, semsourceast.CodeCalls); !slices.Equal(got, handCalls) {
		t.Errorf("b.go's use calls %v, want exactly the hand edges %v", got, handCalls)
	}
	if got := f.objects(use, semsourceast.CodeUses); len(got) != 0 {
		t.Errorf("b.go's use kept checked uses %v", got)
	}
}

// TestWatchEditKeepsCrossPackageUses: a watch edit re-checks one package, but
// its uses of another package's declarations stay (#716 review 1, finding 3).
// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchEditKeepsCrossPackageUses(t *testing.T) {
	f := newGoWatchFixture(t)
	f.write("api/k.go", "package api\n\nconst K = 1\n\ntype T struct{}\n")
	f.write("c.go", "package tc\n\nimport \"example.com/tc/api\"\n\nfunc useK() int { return api.K }\n")
	useK, k := goID(semsourceast.TypeFunction, "useK", "c.go"), goID(semsourceast.TypeConst, "K", "api/k.go")
	f.seed()
	if got := f.objects(useK, semsourceast.CodeUses); !slices.Contains(got, k) {
		t.Fatalf("seed: useK uses %v, want api.K", got)
	}

	f.reset()
	f.write("c.go", "package tc\n\nimport \"example.com/tc/api\"\n\n// edited\nfunc useK() int { return api.K }\n")
	f.watchModify("c.go")
	f.settle()
	if got := f.objects(useK, semsourceast.CodeUses); !slices.Contains(got, k) {
		t.Errorf("after an edit: useK uses %v, want api.K kept", got)
	}
	if got := f.objects(useK, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderChecked}) {
		t.Errorf("after an edit: useK provider %v, want checked", got)
	}
}

// TestWatchEditKeepsImplementsAcrossTheModule: a watch re-check of one
// package compares its types with the module's interfaces, imported or not
// and defined from another (type L api.I), as a full pass does, so a comment edit keeps a type's implements edges, a
// method change drops them, and a sweep after either finds nothing to
// republish (#716 review 2 and 3, findings 3 and 8).
// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchEditKeepsImplementsAcrossTheModule(t *testing.T) {
	f := newGoWatchFixture(t)
	f.write("api/k.go", "package api\n\nconst K = 1\n\ntype I interface{ Run() }\n")
	f.write("d/j.go", "package d\n\ntype J interface{ Run() }\n")
	// A defined interface the hand pass labels a type (#716 review 3).
	f.write("e/l.go", "package e\n\nimport \"example.com/tc/api\"\n\ntype L api.I\n")
	const cSrc = "package c\n\nimport \"example.com/tc/api\"\n\ntype T struct{}\n\nfunc (T) %s() {}\n\nfunc useK() int { return api.K }\n"
	f.write("c/c.go", fmt.Sprintf(cSrc, "Run"))
	tt := goID(semsourceast.TypeStruct, "T", "c/c.go")
	want := []string{goID(semsourceast.TypeInterface, "I", "api/k.go"), goID(semsourceast.TypeInterface, "J", "d/j.go"),
		goID(semsourceast.TypeType, "L", "e/l.go")}
	slices.Sort(want)
	implements := func() []string {
		got := f.objects(tt, semsourceast.CodeImplements)
		slices.Sort(got)
		return got
	}
	f.seed()
	if got := implements(); !slices.Equal(got, want) {
		t.Fatalf("seed: T implements %v, want %v", got, want)
	}

	for _, step := range []struct {
		name, src string
		want      []string
	}{
		{"comment edit", "// edited\n" + fmt.Sprintf(cSrc, "Run"), want},
		{"method change", fmt.Sprintf(cSrc, "Go"), nil},
	} {
		f.reset()
		f.write("c/c.go", step.src)
		f.watchModify("c/c.go")
		f.settle()
		if !slices.Contains(f.payloadIDs(), tt) {
			t.Fatalf("%s: T was not republished", step.name)
		}
		if got := implements(); !slices.Equal(got, step.want) {
			t.Errorf("%s: T implements %v, want %v", step.name, got, step.want)
		}
		if got := f.objects(tt, semsourceast.CodeProvider); !slices.Equal(got, []string{semsourceast.ProviderChecked}) {
			t.Errorf("%s: T provider %v, want checked", step.name, got)
		}
		f.reset()
		f.reindex()
		if slices.Contains(f.payloadIDs(), tt) {
			t.Errorf("%s: the sweep republished T, so the watch check disagreed with a full pass", step.name)
		}
	}
}

// watchBreak delivers what the watcher sends for a Go file that no longer
// parses: its path and the parse error, no result.
func (f *foldFixture) watchBreak(rel string) {
	f.t.Helper()
	_, err := f.c.parseFileWithWatcher(f.ctx, f.pw, f.root+"/"+rel)
	if err == nil {
		f.t.Fatalf("%s still parses", rel)
	}
	f.c.handleWatchEvent(f.ctx, f.pw, semsourceast.WatchEvent{Path: rel, Error: err})
}

// TestWatchSyntaxErrorAndRemovalRecheckSiblings: a sibling that stops parsing,
// or is removed, leaves the package uncheckable, so the unchanged file falls
// back to hand; restoring the bytes that parsed checks it again (#716 review 1,
// finding 4).
// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchSyntaxErrorAndRemovalRecheckSiblings(t *testing.T) {
	use := goID(semsourceast.TypeFunction, "use", "b.go")
	aRun := goMethodID("A", "Run", "a.go")
	provider := func(f *foldFixture) []string { return f.objects(use, semsourceast.CodeProvider) }

	t.Run("syntax error then restore", func(t *testing.T) {
		f := newGoWatchFixture(t)
		f.seed()
		f.reset()
		f.write("a.go", "package tc\n\nfunc (\n")
		f.watchBreak("a.go")
		f.settle()
		if got := provider(f); !slices.Equal(got, []string{semsourceast.ProviderHand}) {
			t.Fatalf("broken a.go: b.go's use provider %v, want hand", got)
		}
		if got := f.objects(use, semsourceast.CodeCalls); slices.Contains(got, aRun) {
			t.Errorf("broken a.go: b.go's use still calls the checked A.Run: %v", got)
		}

		f.reset()
		f.write("a.go", aliasA)
		f.watchModify("a.go")
		f.settle()
		if got := provider(f); !slices.Equal(got, []string{semsourceast.ProviderChecked}) {
			t.Errorf("restored a.go: b.go's use provider %v, want checked", got)
		}
		if got := f.objects(use, semsourceast.CodeCalls); !slices.Contains(got, aRun) {
			t.Errorf("restored a.go: b.go's use calls %v, want A.Run", got)
		}
	})

	t.Run("removal", func(t *testing.T) {
		f := newGoWatchFixture(t)
		f.seed()
		f.reset()
		if err := os.Remove(f.root + "/a.go"); err != nil {
			t.Fatal(err)
		}
		f.c.handleWatchEvent(f.ctx, f.pw, semsourceast.WatchEvent{Operation: semsourceast.OpDelete, Path: "a.go"})
		f.settle()
		if got := provider(f); !slices.Equal(got, []string{semsourceast.ProviderHand}) {
			t.Errorf("a.go removed: b.go's use provider %v, want hand", got)
		}
		if got := f.objects(use, semsourceast.CodeCalls); slices.Contains(got, aRun) {
			t.Errorf("a.go removed: b.go's use still calls A.Run: %v", got)
		}
	})
}

// TestWatchRecheckSkipsASiblingThatEscapesTheRoot: a sibling replaced by a
// link to a file outside the root is never re-read by a re-check, so nothing
// declared there is published (#716 review 1, finding 1).
// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatchRecheckSkipsASiblingThatEscapesTheRoot(t *testing.T) {
	// run links s.go to a file outside the root holding src, edits a.go, and
	// returns what the re-check published for b.go's use.
	run := func(src string) map[string][]string {
		f := newGoWatchFixture(t)
		f.write("s.go", "package tc\n\nfunc Inside() {}\n")
		f.seed()

		outside := filepath.Join(t.TempDir(), "outside.go")
		if err := os.WriteFile(outside, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(f.root, "s.go")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(f.root, "s.go")); err != nil {
			t.Skipf("symlink: %v", err)
		}
		f.reset()
		f.write("a.go", aliasA+"\n// edited\n")
		f.watchModify("a.go")
		f.settle()

		if slices.Contains(f.payloadIDs(), goID(semsourceast.TypeFunction, "Outside", "s.go")) {
			t.Fatal("a re-check published a declaration from outside the root")
		}
		use := goID(semsourceast.TypeFunction, "use", "b.go")
		out := map[string][]string{}
		for _, p := range []string{semsourceast.CodeCalls, semsourceast.CodeUses, semsourceast.CodeProvider} {
			out[p] = f.objects(use, p)
		}
		return out
	}
	// The outside bytes, well-formed or not, never reach the check (#716
	// review 2, finding 1): the load falls back before the go command runs.
	good := run("package tc\n\nfunc Outside() {}\n")
	bad := run("package tc\n\nfunc Outside( {\n")
	if !maps.EqualFunc(good, bad, slices.Equal[[]string]) {
		t.Errorf("the outside file's bytes changed the graph: %v, then %v", good, bad)
	}
}

// TestImportedPackageLinkedOutsideTheRootIsNeverRead: a package the edited
// one imports, whether one file of it or its whole directory is a link
// resolving outside the root, is never read by the go command on seed or
// watch: what T implements is the same whichever alias the outside file
// declares (#716 review 3, finding 1). When the package is a nested module
// the root's go.mod selects with a replace line, and a file of it links
// outside the root or the module sits under a linked parent directory, the
// load falls back to the hand resolver before the go command runs (#716
// review 4, finding 1).
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestImportedPackageLinkedOutsideTheRootIsNeverRead(t *testing.T) {
	const cSrc = "package c\n\nimport \"example.com/tc/dep\"\n\ntype I interface{ Run(int) }\n\ntype T struct{}\n\nfunc (T) Run(dep.Arg) {}\n"
	const (
		linkedFile = iota
		linkedDir
		replacedLinkedFile
		replacedUnderLinkedParent
	)
	run := func(form int, alias string) [2][]string {
		f := newGoWatchFixture(t)
		f.write("c/c.go", cSrc)
		outside := t.TempDir()
		arg := "package dep\n\ntype Arg = " + alias + "\n"
		if err := os.WriteFile(filepath.Join(outside, "arg.go"), []byte(arg), 0o644); err != nil {
			t.Fatal(err)
		}
		const replaced = "module example.com/tc\n\ngo 1.22\n\nrequire example.com/tc/dep v0.0.0\n\nreplace example.com/tc/dep => ./%s\n"
		var err error
		switch form {
		case linkedDir:
			err = os.Symlink(outside, filepath.Join(f.root, "dep"))
		case linkedFile, replacedLinkedFile:
			if form == replacedLinkedFile {
				f.write("go.mod", fmt.Sprintf(replaced, "dep"))
				f.write("dep/go.mod", "module example.com/tc/dep\n\ngo 1.22\n")
			}
			f.write("dep/dep.go", "package dep\n")
			err = os.Symlink(filepath.Join(outside, "arg.go"), filepath.Join(f.root, "dep", "arg.go"))
		case replacedUnderLinkedParent:
			// The link sits in a nested module the root's walk skips, so
			// only the check on the replaced module's own path sees it.
			f.write("go.mod", fmt.Sprintf(replaced, "sub/ext/dep"))
			f.write("sub/go.mod", "module example.com/tc/sub\n\ngo 1.22\n")
			writeFiles(t, outside, map[string]string{"dep/go.mod": "module example.com/tc/dep\n\ngo 1.22\n", "dep/arg.go": arg})
			err = os.Symlink(outside, filepath.Join(f.root, "sub", "ext"))
		}
		if err != nil {
			t.Skipf("symlink: %v", err)
		}
		tt := goID(semsourceast.TypeStruct, "T", "c/c.go")
		f.seed()
		seeded := append(f.objects(tt, semsourceast.CodeImplements), f.objects(tt, semsourceast.CodeProvider)...)
		f.reset()
		f.write("c/c.go", "// edited\n"+cSrc)
		f.watchModify("c/c.go")
		f.settle()
		watched := append(f.objects(tt, semsourceast.CodeImplements), f.objects(tt, semsourceast.CodeProvider)...)
		return [2][]string{seeded, watched}
	}
	for _, form := range []struct {
		name string
		form int
	}{
		{"a linked file", linkedFile},
		{"a linked directory", linkedDir},
		{"a linked file in a replaced nested module", replacedLinkedFile},
		{"a replaced nested module under a linked parent", replacedUnderLinkedParent},
	} {
		asInt, asString := run(form.form, "int"), run(form.form, "string")
		for i, when := range []string{"seed", "watch edit"} {
			if !slices.Equal(asInt[i], asString[i]) {
				t.Errorf("%s, %s: the outside alias changed T: %v as int, %v as string", form.name, when, asInt[i], asString[i])
			}
			if form.form < replacedLinkedFile {
				continue
			}
			for _, got := range [][]string{asInt[i], asString[i]} {
				if !slices.Contains(got, semsourceast.ProviderHand) || slices.Contains(got, semsourceast.ProviderChecked) {
					t.Errorf("%s, %s: T is %v, want the hand fallback", form.name, when, got)
				}
			}
		}
	}
}

// TestCheckInputsNeverReadALinkOutsideTheRoot: a module file linked outside
// the root hashes to the same marker whatever it holds (#716 review 2,
// finding 1).
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestCheckInputsNeverReadALinkOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"go.mod": "module example.com/x\n", "x.go": "package x\n"})
	outside := filepath.Join(t.TempDir(), "go.sum")
	if err := os.Symlink(outside, filepath.Join(root, "go.sum")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	results := []*semsourceast.ParseResult{{Path: "x.go"}}
	var seen []string
	for _, b := range []string{"one\n", "two\n"} {
		if err := os.WriteFile(outside, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, checkInputs(root, results)["go.sum"])
	}
	if seen[0] != seen[1] || seen[0] == "" {
		t.Errorf("go.sum linked outside the root hashed to %q then %q, want one unread marker", seen[0], seen[1])
	}
}

// TestCheckedEdgesKeepTheNestedModuleMarkerOnSeedAndWatch: a nested module
// the root replaces with its own directory stays the external marker under
// the checker too, on the seed and on a watch edit (code-call-graph: A nested
// module the caller replaces with its own directory stays unresolved; #716
// review 1, finding 2).
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckedEdgesKeepTheNestedModuleMarkerOnSeedAndWatch(t *testing.T) {
	f := newGoWatchFixture(t)
	f.write("go.mod", "module example.com/tc\n\ngo 1.22\n\nrequire example.com/tc/api v0.0.0\n\nreplace example.com/tc/api => ./api\n")
	f.write("api/go.mod", "module example.com/tc/api\n\ngo 1.22\n")
	f.write("api/api.go", "package api\n\nfunc Run() {}\n")
	f.write("c.go", "package tc\n\nimport \"example.com/tc/api\"\n\nfunc callRun() { api.Run() }\n")
	callRun, apiRun := goID(semsourceast.TypeFunction, "callRun", "c.go"), goID(semsourceast.TypeFunction, "Run", "api/api.go")
	check := func(when string) {
		t.Helper()
		calls := f.objects(callRun, semsourceast.CodeCalls)
		if slices.Contains(calls, apiRun) || !slices.Contains(calls, "external:example.com/tc/api.Run") {
			t.Errorf("%s: callRun calls %v, want the marker and no api/api.go Run", when, calls)
		}
		if got := f.objects(callRun, semsourceast.CodeUses); slices.Contains(got, apiRun) {
			t.Errorf("%s: callRun uses %v", when, got)
		}
		if got := f.objects(callRun, semsourceast.CodeProvider); !slices.Contains(got, semsourceast.ProviderChecked) {
			t.Errorf("%s: callRun provider %v, want checked", when, got)
		}
	}
	f.seed()
	check("seed")
	f.reset()
	f.write("c.go", "package tc\n\nimport \"example.com/tc/api\"\n\n// edited\nfunc callRun() { api.Run() }\n")
	f.watchModify("c.go")
	f.settle()
	check("watch")
}
