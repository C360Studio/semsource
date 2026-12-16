package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/source/ast"
)

// usesEngine is the other repository's checkout, and what the consumer's go.mod
// requires of it. The released version is what the go command compiles against.
var usesEngine = map[string]string{
	"go.mod": "module example.org/engine\n\ngo 1.22\n",
	"msg/types.go": `package msg

type Triple struct{ Subject string }

type Phase string

type Alias = Triple

type Doer interface{ Do() }

type Counter struct{}

func (*Counter) Inc() {}

func Plain() {}
`,
	"msg/values.go": `package msg

import "errors"

const Invalid = 3

const (
	First, Second = iota, iota
)

var ErrBad = errors.New("bad")
`,
	"msg/generic.go":  "package msg\n\nfunc GetOr[T any](v T) T { return v }\n",
	"msg/generic2.go": "package msg\n\ntype T struct{}\n\nfunc (*T) Inc() {}\n\nfunc Same[T any]() *T { return new(T) }\n",
	// Declared only under a constraint that holds in every build we run.
	"msg/tagged.go": "//go:build !neverset\n\npackage msg\n\nconst Tagged = 1\n\nvar TaggedVar = 1\n\ntype TaggedType struct{}\n\nfunc TaggedGen[T any](v T) T { return v }\n",
	// One build sees one declaration; the index cannot tell which.
	"msg/twice_a.go": "//go:build !neverset\n\npackage msg\n\nconst Twice = 1\n",
	"msg/twice_b.go": "//go:build neverset\n\npackage msg\n\nconst Twice = 2\n",
	// A file its build tag switches off declares names other files declare as
	// another kind: two files declare each name.
	"msg/clash.go":     "package msg\n\ntype ClashType struct{}\n\nconst ClashConst = 1\n\nvar ClashVar = 1\n\nfunc ClashGen[T any](v T) T { return v }\n",
	"msg/clash_off.go": "//go:build neverset\n\npackage msg\n\nconst ClashType = 4\n\ntype ClashConst int\n\nfunc ClashVar() {}\n\nvar ClashGen int\n",
	"msg/hook.go":      "package msg\n\nvar Hook = func() {}\n",
	// Published by the release the consumer pins, gone from the checkout.
	"msg/gone.go": "package msg\n\nconst Gone = 1\n\nvar GoneVar = 1\n\ntype GoneType struct{}\n\nfunc GoneGen[T any](v T) T { return v }\n",
}

const usesConsumer = `package use

import (
	"strings"

	"example.org/engine/msg"
)

type Holder struct{ T msg.Triple }

func takesStruct(t msg.Triple) {}

func namedType() { _ = msg.Phase("x") }

func aliased() { _ = msg.Alias{} }

func iface() msg.Doer { return nil }

func constant(n int) bool { return n == msg.Invalid }

func grouped() int { return msg.Second }

func variable() error { return msg.ErrBad }

func callsGeneric() { msg.GetOr(1) }

func instantiates() { msg.GetOr[int](1) }

func genericValue() func(int) int { return msg.GetOr[int] }

func callsVariable() { msg.Hook() }

func field(t struct{ msg.Triple }) string { return t.Subject }

func unlinked() {
	_, _, _, _ = msg.Tagged, msg.TaggedVar, msg.TaggedType{}, msg.TaggedGen(1)
	_ = msg.Twice
	_, _, _, _ = msg.ClashType{}, msg.ClashConst, msg.ClashVar, msg.ClashGen(1)
	_, _, _, _ = msg.Gone, msg.GoneVar, msg.GoneType{}, msg.GoneGen(1)
	_ = strings.Builder{}
}
`

// checkedConsumer indexes the engine's checkout, then the consumer's files
// against its view, type-checked, and returns both passes' results.
func checkedConsumer(t *testing.T, files map[string]string) (engine, app []*ast.ParseResult) {
	t.Helper()
	needGo(t)
	goSum := testutil.ServeGoModule(t, "example.org/engine", usesEngine)
	checkout := t.TempDir()
	writePeerTree(t, checkout, usesEngine)
	if err := os.Remove(filepath.Join(checkout, "msg/gone.go")); err != nil {
		t.Fatal(err)
	}
	engine, view := indexPeer(t, "engine", checkout)

	root := t.TempDir()
	writePeerTree(t, root, files)
	writePeerTree(t, root, map[string]string{"go.sum": goSum})
	p := NewParser(crossAuth, "app", root)
	p.SetPeers(servedBy(view), rootModule(t, root))
	for rel := range files {
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		r, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		app = append(app, r)
	}
	cfg := CheckConfig{Root: root, Admission: p.Admission(), Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}
	if f := Check(context.Background(), cfg, app); len(f) != 0 {
		t.Fatalf("type check failures: %v", f)
	}
	return engine, app
}

const usesGoMod = "module example.org/app\n\ngo 1.22\n\nrequire example.org/engine v1.0.0\n"

// engineTargets are e's targets in the engine's repository, by predicate.
func engineTargets(e *ast.CodeEntity) (calls, uses []string) {
	keep := func(ids []string) (out []string) {
		for _, id := range ids {
			if strings.Contains(id, ".engine.golang.") {
				out = append(out, id)
			}
		}
		return out
	}
	return keep(e.Calls), keep(e.Uses)
}

// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestCheckedUsesLinkAnotherRepositorysDeclarations(t *testing.T) {
	engine, app := checkedConsumer(t, map[string]string{"go.mod": usesGoMod, "use/use.go": usesConsumer})
	for _, tc := range []struct {
		fn    string
		typ   ast.CodeEntityType
		name  string
		calls bool
	}{
		{"takesStruct", ast.TypeStruct, "Triple", false},
		{"namedType", ast.TypeType, "Phase", false},
		{"aliased", ast.TypeType, "Alias", false},
		{"iface", ast.TypeInterface, "Doer", false},
		{"constant", ast.TypeConst, "Invalid", false},
		{"grouped", ast.TypeConst, "Second", false},
		{"variable", ast.TypeVar, "ErrBad", false},
		{"callsGeneric", ast.TypeFunction, "GetOr", true},
		{"instantiates", ast.TypeFunction, "GetOr", true},
		{"callsVariable", ast.TypeVar, "Hook", false}, // no function is named
		{"genericValue", ast.TypeFunction, "GetOr", false},
	} {
		e := entityByID(app, peerFunction("app", tc.fn, "use/use.go"))
		calls, uses := engineTargets(e)
		want := []string{publishedID(t, engine, tc.typ, tc.name)}
		wantCalls, wantUses := want, []string(nil)
		if !tc.calls {
			wantCalls, wantUses = nil, want
		}
		if !slices.Equal(calls, wantCalls) || !slices.Equal(uses, wantUses) {
			t.Errorf("%s: calls %v uses %v, want calls %v uses %v", tc.fn, calls, uses, wantCalls, wantUses)
		}
	}
	holder := entityByID(app, ast.NewCodeEntity(crossAuth, "golang", "app", ast.TypeStruct, "Holder", "use/use.go").ID)
	if _, uses := engineTargets(holder); !slices.Equal(uses, []string{publishedID(t, engine, ast.TypeStruct, "Triple")}) {
		t.Errorf("Holder uses %v, want the engine's Triple", uses)
	}
}

// TestCheckedUsesOfUnadmittedNamesGetNoEdge: a name under a build constraint,
// declared twice, or absent from the other repository's index, a field and a
// standard-library type link to nothing.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestCheckedUsesOfUnadmittedNamesGetNoEdge(t *testing.T) {
	engine, app := checkedConsumer(t, map[string]string{"go.mod": usesGoMod, "use/use.go": usesConsumer})
	e := entityByID(app, peerFunction("app", "unlinked", "use/use.go"))
	if e.Provider != ast.ProviderChecked {
		t.Fatalf("unlinked provider = %q, want checked", e.Provider)
	}
	if calls, uses := engineTargets(e); len(calls)+len(uses) != 0 || len(e.Uses) != 0 {
		t.Errorf("unlinked: calls %v uses %v, want no edge into the engine and no other use", calls, e.Uses)
	}
	f := entityByID(app, peerFunction("app", "field", "use/use.go"))
	if _, uses := engineTargets(f); !slices.Equal(uses, []string{publishedID(t, engine, ast.TypeStruct, "Triple")}) {
		t.Errorf("field: uses %v, want the struct alone, not its field", uses)
	}
}

// TestCalledVariableIndexedAsAConstantIsUsed: the release the consumer pins
// declares Hook as a function variable and the other repository's index holds a
// constant of that name. The call is a use of it, never a call, on the check
// and when its resolution is applied again (a frozen re-link).
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestCalledVariableIndexedAsAConstantIsUsed(t *testing.T) {
	needGo(t)
	goSum := testutil.ServeGoModule(t, "example.org/engine", usesEngine)
	checkout := t.TempDir()
	writePeerTree(t, checkout, usesEngine)
	writePeerTree(t, checkout, map[string]string{"msg/hook.go": "package msg\n\nconst Hook = 42\n"})
	engine, view := indexPeer(t, "engine", checkout)
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{"go.mod": usesGoMod, "go.sum": goSum,
		"a.go": "package app\n\nimport \"example.org/engine/msg\"\n\nfunc F() { msg.Hook() }\n"})
	p := NewParser(crossAuth, "app", root)
	p.SetPeers(servedBy(view), rootModule(t, root))
	parse := func() []*ast.ParseResult {
		r, err := p.ParseFile(context.Background(), filepath.Join(root, "a.go"))
		if err != nil {
			t.Fatal(err)
		}
		return []*ast.ParseResult{r}
	}
	first := parse()
	res, failures := Resolve(context.Background(), CheckConfig{Root: root, Admission: p.Admission(),
		Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}, first)
	if len(failures) != 0 {
		t.Fatalf("type check failures: %v", failures)
	}
	want := []string{publishedID(t, engine, ast.TypeConst, "Hook")}
	for step, results := range map[string][]*ast.ParseResult{"check": first, "applied again": parse()} {
		res.Apply(results, p.Admission())
		calls, uses := engineTargets(entityByID(results, peerFunction("app", "F", "a.go")))
		if len(calls) != 0 || !slices.Equal(uses, want) {
			t.Errorf("%s: calls %v uses %v, want uses %v alone", step, calls, uses, want)
		}
	}
}

// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestCheckedUsesWithheldByAReplaceOrWorkspace(t *testing.T) {
	const src = "package app\n\nimport \"example.org/engine/msg\"\n\nfunc F() (msg.Triple, int) { return msg.Triple{}, msg.Invalid }\n"
	for name, files := range map[string]map[string]string{
		// The replacement names the same release, so the package still checks.
		"replace":   {"go.mod": usesGoMod + "\nreplace example.org/engine => example.org/engine v1.0.0\n", "a.go": src},
		"workspace": {"go.mod": usesGoMod, "go.work": "go 1.22\n\nuse .\n", "a.go": src},
	} {
		t.Run(name, func(t *testing.T) {
			_, app := checkedConsumer(t, files)
			e := entityByID(app, peerFunction("app", "F", "a.go"))
			if e.Provider != ast.ProviderChecked {
				t.Fatalf("F provider = %q, want checked", e.Provider)
			}
			if calls, uses := engineTargets(e); len(calls)+len(uses) != 0 {
				t.Errorf("F calls %v uses %v, want none into the engine", calls, uses)
			}
		})
	}
}

// TestHandGenericCallLinksAndTypesNoLocal: without a type check, a plain call
// to another repository's generic function links, and its result, whose written
// type names a type parameter, is never taken for the package's type of that
// name.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestHandGenericCallLinksAndTypesNoLocal(t *testing.T) {
	checkout := t.TempDir()
	writePeerTree(t, checkout, usesEngine)
	engine, view := indexPeer(t, "engine", checkout)
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{"go.mod": usesGoMod,
		"a.go": "package app\n\nimport \"example.org/engine/msg\"\n\nfunc F() {\n\tv := msg.Same()\n\tv.Inc()\n\tmsg.TaggedGen(1)\n\tmsg.ClashGen(1)\n}\n"})
	got := peerCallsOf(t, "app", root, "a.go", peerFunction("app", "F", "a.go"), servedBy(view))
	// "v.Inc" is the raw name an untyped receiver leaves, which no entity has.
	want := []string{publishedID(t, engine, ast.TypeFunction, "Same"), "v.Inc",
		"external:example.org/engine/msg.TaggedGen", "external:example.org/engine/msg.ClashGen"}
	if !slices.Equal(got, want) {
		t.Fatalf("F calls %v, want %v", got, want)
	}
}

// vendoredEngine is an app whose engine dependency is vendored, as go mod
// vendor lays it out.
func vendoredEngine(goMod, modulesTxt string) map[string]string {
	return map[string]string{
		"go.mod":             goMod,
		"vendor/modules.txt": modulesTxt,
		"vendor/example.org/engine/msg/msg.go": "package msg\n\ntype Triple struct{ Subject string }\n\nconst Invalid = 3\n\n" +
			"const Gone = 1\n\nfunc Plain() {}\n",
		"a.go": "package app\n\nimport \"example.org/engine/msg\"\n\nfunc F() int { _ = msg.Triple{}; msg.Plain(); return msg.Invalid }\n\n" +
			"func G() int { return msg.Gone }\n",
	}
}

const engineModulesTxt = "# example.org/engine v1.0.0\n## explicit; go 1.22\nexample.org/engine/msg\n"

// TestVendoredDependencyLinksToItsRepository: a checked use or call of a
// vendored package targets the repository indexed under its import path,
// whether or not the vendored copy is indexed, on the first check and when a
// check made before that repository was indexed is applied again. The copy is
// the target only while no repository serves the import, and neither is under
// a covering replace.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestVendoredDependencyLinksToItsRepository(t *testing.T) {
	needGo(t)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "")
	checkout := t.TempDir()
	writePeerTree(t, checkout, usesEngine)
	if err := os.Remove(filepath.Join(checkout, "msg/gone.go")); err != nil {
		t.Fatal(err)
	}
	engine, view := indexPeer(t, "engine", checkout)
	peers := servedBy(view)
	const copyRel = "vendor/example.org/engine/msg/msg.go"
	local := func(typ ast.CodeEntityType, name string) string {
		return ast.NewCodeEntity(crossAuth, "golang", "app", typ, name, copyRel).ID
	}
	type edges struct{ calls, uses []string }
	sorted := func(ids ...string) []string { slices.Sort(ids); return ids }
	peerF := edges{[]string{publishedID(t, engine, ast.TypeFunction, "Plain")},
		sorted(publishedID(t, engine, ast.TypeStruct, "Triple"), publishedID(t, engine, ast.TypeConst, "Invalid"))}
	localF := edges{[]string{local(ast.TypeFunction, "Plain")}, sorted(local(ast.TypeStruct, "Triple"), local(ast.TypeConst, "Invalid"))}
	localG := edges{uses: []string{local(ast.TypeConst, "Gone")}}
	replaced := vendoredEngine(usesGoMod+"\nreplace example.org/engine => ../engine\n",
		"# example.org/engine v1.0.0 => ../engine\n## explicit; go 1.22\nexample.org/engine/msg\n# example.org/engine => ../engine\n")

	for _, tc := range []struct {
		name           string
		files          map[string]string
		vendor         bool // the copy is indexed
		checked, again PeerLookup
		f, g           edges // after the check
		againF, againG edges // after applying it again
	}{
		{"copy not indexed", vendoredEngine(usesGoMod, engineModulesTxt), false, peers, peers, peerF, edges{}, peerF, edges{}},
		{"copy indexed", vendoredEngine(usesGoMod, engineModulesTxt), true, peers, peers, peerF, edges{}, peerF, edges{}},
		{"copy not indexed, repository later", vendoredEngine(usesGoMod, engineModulesTxt), false, nil, peers, edges{}, edges{}, peerF, edges{}},
		{"copy indexed, repository later", vendoredEngine(usesGoMod, engineModulesTxt), true, nil, peers, localF, localG, peerF, edges{}},
		{"replaced", replaced, true, peers, peers, edges{}, edges{}, edges{}, edges{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writePeerTree(t, root, tc.files)
			p := NewParser(crossAuth, "app", root)
			parse := func(lookup PeerLookup) (out []*ast.ParseResult) {
				p.SetPeers(lookup, rootModule(t, root))
				rels := []string{"a.go"}
				if tc.vendor {
					rels = append(rels, copyRel)
				}
				for _, rel := range rels {
					r, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, r)
				}
				return out
			}
			verify := func(step, fn string, results []*ast.ParseResult, want edges) {
				t.Helper()
				e := entityByID(results, peerFunction("app", fn, "a.go"))
				if e.Provider != ast.ProviderChecked {
					t.Fatalf("%s: %s provider = %q, want checked", step, fn, e.Provider)
				}
				calls := slices.DeleteFunc(slices.Clone(e.Calls), func(id string) bool { return strings.HasPrefix(id, "external:") })
				if !slices.Equal(calls, want.calls) || !slices.Equal(e.Uses, want.uses) {
					t.Errorf("%s: %s calls %v uses %v, want calls %v uses %v", step, fn, calls, e.Uses, want.calls, want.uses)
				}
			}
			first := parse(tc.checked)
			res, failures := Resolve(context.Background(), CheckConfig{Root: root, Admission: p.Admission(),
				Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}, first)
			if len(failures) != 0 {
				t.Fatalf("type check failures: %v", failures)
			}
			res.Apply(first, p.Admission())
			verify("check", "F", first, tc.f)
			verify("check", "G", first, tc.g)
			second := parse(tc.again)
			res.Apply(second, p.Admission())
			verify("applied again", "F", second, tc.againF)
			verify("applied again", "G", second, tc.againG)
		})
	}
}
