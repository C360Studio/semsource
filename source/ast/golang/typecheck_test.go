package golang

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// tcFixture is a self-contained module whose uses the hand resolver cannot
// link (go-type-checked-uses-trial task 1.1): a constant used in a body, a
// function used as a value, a type built in a body, and an implementer whose
// methods take context.Context and return a channel.
var tcFixture = map[string]string{
	"go.mod": "module example.com/tc\n\ngo 1.22\n",
	"reader.go": `package tc

const DefaultSubject = "graph.query.entity"

type Reader struct{ subject string }

type Holder struct{ R Reader }

func NewReader() *Reader {
	r := &Reader{}
	r.subject = DefaultSubject
	return r
}
`,
	"registry.go": `package tc

type Registration struct{ Factory func() any }

func CreateX() any { return nil }

func Register() Registration {
	return Registration{Factory: CreateX}
}
`,
	"payload.go": `package tc

type Payload struct{ N int }

func marshal() int {
	p := Payload{N: 1}
	return p.N
}
`,
	"handler.go": `package tc

import "context"

type Handler interface {
	Ingest(ctx context.Context) error
	Events() <-chan string
}

type Impl struct{}

func (Impl) Ingest(context.Context) error { return nil }

func (Impl) Events() <-chan string { return nil }

type PImpl struct{}

func (*PImpl) Ingest(context.Context) error { return nil }

func (*PImpl) Events() <-chan string { return nil }
`,
	"locals.go": `package tc

import "math"

func reads(p int, r *Reader) int {
	x := len("a")
	_ = r.subject
	return x + p + math.MaxInt8
}
`,
}

// tcID is the oracle for a fixture entity's ID: its name and kind against the
// file that declares it, built the way the parser's IDs are documented to be.
func tcID(kind ast.CodeEntityType, name, file string) string {
	return ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", kind, name, file).ID
}

func tcMethodID(recv, name, file string) string {
	return ast.NewScopedCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeMethod, []string{recv}, name, file).ID
}

// writeModule writes files under a fresh root and returns it.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// parseModule runs the hand parser over every .go file under root.
func parseModule(t *testing.T, root string) []*ast.ParseResult {
	t.Helper()
	p := NewParser(testAuthority("acme"), "proj", root)
	var rels []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			rel, _ := filepath.Rel(root, path)
			rels = append(rels, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(rels)
	var out []*ast.ParseResult
	for _, rel := range rels {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		out = append(out, res)
	}
	return out
}

func entityByID(results []*ast.ParseResult, id string) *ast.CodeEntity {
	for _, r := range results {
		for _, e := range r.Entities {
			if e.ID == id {
				return e
			}
		}
	}
	return nil
}

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
}

func checkModule(t *testing.T, root string, results []*ast.ParseResult, loads ...CheckLoad) []CheckFailure {
	t.Helper()
	if len(loads) == 0 {
		loads = []CheckLoad{{Dir: root, Pattern: "./..."}}
	}
	return Check(context.Background(), CheckConfig{Root: root, Loads: loads}, results)
}

// spec: code-call-graph / Go uses are type-checked at ingest where the toolchain can load the package
func TestCheckAddsUsesTheHandResolverMisses(t *testing.T) {
	needGo(t)
	root := writeModule(t, tcFixture)
	results := parseModule(t, root)

	// The hand pass alone links none of these (the premise of the trial).
	newReader := entityByID(results, tcID(ast.TypeFunction, "NewReader", "reader.go"))
	impl := entityByID(results, tcID(ast.TypeStruct, "Impl", "handler.go"))
	if newReader == nil || impl == nil {
		t.Fatal("fixture entities missing")
	}
	handler := tcID(ast.TypeInterface, "Handler", "handler.go")
	if slices.Contains(impl.Implements, handler) {
		t.Fatalf("premise: hand resolver already links Impl -> Handler: %v", impl.Implements)
	}

	if f := checkModule(t, root, results); len(f) != 0 {
		t.Fatalf("failures = %v, want none", f)
	}

	cases := []struct {
		name      string
		src       string
		wantUses  []string
		wantCalls []string
	}{
		{"constant in a body", tcID(ast.TypeFunction, "NewReader", "reader.go"),
			[]string{tcID(ast.TypeConst, "DefaultSubject", "reader.go"), tcID(ast.TypeStruct, "Reader", "reader.go")}, nil},
		{"function as a value", tcID(ast.TypeFunction, "Register", "registry.go"),
			[]string{tcID(ast.TypeFunction, "CreateX", "registry.go"), tcID(ast.TypeStruct, "Registration", "registry.go"),
				"acme.test-platform.proj.golang.field.registry-go-Registration-Factory"}, nil},
		{"type built in a body", tcID(ast.TypeFunction, "marshal", "payload.go"),
			[]string{tcID(ast.TypeStruct, "Payload", "payload.go"),
				"acme.test-platform.proj.golang.field.payload-go-Payload-N"}, nil},
		{"locals, params, fields, builtins, stdlib", tcID(ast.TypeFunction, "reads", "locals.go"),
			[]string{tcID(ast.TypeStruct, "Reader", "reader.go")}, nil},
	}
	for _, tc := range cases {
		e := entityByID(results, tc.src)
		if e == nil {
			t.Fatalf("%s: no entity %s", tc.name, tc.src)
		}
		got := slices.Clone(e.Uses)
		want := slices.Clone(tc.wantUses)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: Uses = %v, want %v", tc.name, got, want)
		}
		// Markers (builtin:, external:) are the hand pass's and stay.
		calls := slices.DeleteFunc(slices.Clone(e.Calls), func(c string) bool { return strings.Contains(c, ":") })
		if len(calls) != len(tc.wantCalls) {
			t.Errorf("%s: entity Calls = %v, want %v", tc.name, calls, tc.wantCalls)
		}
		if e.Provider != ast.ProviderChecked {
			t.Errorf("%s: Provider = %q, want checked", tc.name, e.Provider)
		}
	}
	if !slices.Contains(impl.Implements, handler) {
		t.Errorf("Impl.Implements = %v, want %s", impl.Implements, handler)
	}
	if p := entityByID(results, tcID(ast.TypeStruct, "PImpl", "handler.go")); !slices.Contains(p.Implements, handler) {
		t.Errorf("PImpl (pointer receivers) Implements = %v, want %s", p.Implements, handler)
	}
	// A pair the hand pass links as a reference gets no uses duplicate.
	holder := entityByID(results, tcID(ast.TypeStruct, "Holder", "reader.go"))
	reader := tcID(ast.TypeStruct, "Reader", "reader.go")
	if !slices.Contains(holder.References, reader) || len(holder.Uses) != 0 {
		t.Errorf("Holder: references %v uses %v, want the confirmed reference and no uses", holder.References, holder.Uses)
	}
	if h := entityByID(results, handler); slices.Contains(h.Implements, handler) {
		t.Error("an interface must never implement itself")
	}
}

// spec: code-call-graph / In a checked Go package the type checker wins
func TestCheckDropsUnconfirmedHandEdges(t *testing.T) {
	needGo(t)
	root := writeModule(t, tcFixture)
	results := parseModule(t, root)

	marshal := entityByID(results, tcID(ast.TypeFunction, "marshal", "payload.go"))
	wrong := tcID(ast.TypeFunction, "CreateX", "registry.go")
	marker := "external:example.com/other.Thing"
	marshal.Calls = append(marshal.Calls, wrong, marker)
	marshal.References = append(marshal.References, tcID(ast.TypeStruct, "Reader", "reader.go"))

	checkModule(t, root, results)

	if slices.Contains(marshal.Calls, wrong) {
		t.Errorf("unconfirmed hand call to %s survived: %v", wrong, marshal.Calls)
	}
	if !slices.Contains(marshal.Calls, marker) {
		t.Errorf("a marker is not the checker's to judge; Calls = %v", marshal.Calls)
	}
	if len(marshal.References) != 0 {
		t.Errorf("unconfirmed hand reference survived: %v", marshal.References)
	}
}

// spec: code-call-graph / A Go package that cannot be checked keeps its hand edges
func TestCheckTypeErrorKeepsHandEdges(t *testing.T) {
	needGo(t)
	files := map[string]string{
		"go.mod": "module example.com/tc\n\ngo 1.22\n",
		"ok.go":  "package tc\n\nconst K = 1\n\nfunc F() int { return K }\n",
		"broken/broken.go": `package broken

const K = 1

func G() int { return K + undefinedName }
`,
	}
	root := writeModule(t, files)
	results := parseModule(t, root)
	g := entityByID(results, tcID(ast.TypeFunction, "G", "broken/broken.go"))
	before := slices.Clone(g.Calls)

	failures := checkModule(t, root, results)
	if len(failures) != 1 || !strings.Contains(failures[0].Reason, "broken") {
		t.Fatalf("failures = %v, want one naming the broken package", failures)
	}
	if g.Provider != ast.ProviderHand || len(g.Uses) != 0 || !slices.Equal(g.Calls, before) {
		t.Errorf("broken G: provider %q uses %v calls %v, want hand edges only", g.Provider, g.Uses, g.Calls)
	}
	f := entityByID(results, tcID(ast.TypeFunction, "F", "ok.go"))
	if f.Provider != ast.ProviderChecked || !slices.Equal(f.Uses, []string{tcID(ast.TypeConst, "K", "ok.go")}) {
		t.Errorf("sibling F: provider %q uses %v, want checked with K", f.Provider, f.Uses)
	}
}

// spec: code-call-graph / A Go package that cannot be checked keeps its hand edges
func TestCheckOfflineUncachedDependencyFallsBack(t *testing.T) {
	needGo(t)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("GOWORK", "off")

	dep := writeModule(t, map[string]string{
		"go.mod": "module example.com/needsdep\n\ngo 1.22\n\nrequire example.com/missing v1.0.0\n",
		"a.go":   "package needsdep\n\nimport \"example.com/missing\"\n\nconst K = 1\n\nfunc F() int { return K + missing.N }\n",
	})
	results := parseModule(t, dep)
	f := entityByID(results, tcID(ast.TypeFunction, "F", "a.go"))
	before := slices.Clone(f.Calls)
	if failures := checkModule(t, dep, results); len(failures) == 0 {
		t.Fatal("an uncached external dependency offline must report a failure")
	}
	if f.Provider != ast.ProviderHand || len(f.Uses) != 0 || !slices.Equal(f.Calls, before) {
		t.Errorf("F: provider %q uses %v calls %v, want hand edges only", f.Provider, f.Uses, f.Calls)
	}

	// A self-contained module still checks with no network and no cache.
	self := writeModule(t, tcFixture)
	sres := parseModule(t, self)
	if failures := checkModule(t, self, sres); len(failures) != 0 {
		t.Fatalf("self-contained module offline: failures %v", failures)
	}
	if e := entityByID(sres, tcID(ast.TypeFunction, "NewReader", "reader.go")); e.Provider != ast.ProviderChecked {
		t.Errorf("self-contained NewReader provider = %q, want checked", e.Provider)
	}
}

// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckNoGoCommandIsAFailureNotAPanic(t *testing.T) {
	root := writeModule(t, tcFixture)
	results := parseModule(t, root)
	t.Setenv("PATH", t.TempDir())
	failures := checkModule(t, root, results)
	if len(failures) == 0 {
		t.Fatal("no go command must report a failure")
	}
	for _, r := range results {
		for _, e := range r.Entities {
			if e.Provider != ast.ProviderHand || len(e.Uses) != 0 {
				t.Fatalf("%s: provider %q uses %v, want hand and none", e.ID, e.Provider, e.Uses)
			}
		}
	}
}

// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestCheckAliasRetargetReachesSibling(t *testing.T) {
	needGo(t)
	files := map[string]string{
		"go.mod": "module example.com/tc\n\ngo 1.22\n",
		"a.go": `package tc

type A struct{}

func (A) Run() {}

type B struct{}

func (B) Run() {}

type Client = A
`,
		"b.go": "package tc\n\nfunc use(c Client) { c.Run() }\n",
	}
	root := writeModule(t, files)
	use := tcID(ast.TypeFunction, "use", "b.go")
	aRun, bRun := tcMethodID("A", "Run", "a.go"), tcMethodID("B", "Run", "a.go")

	results := parseModule(t, root)
	checkModule(t, root, results, CheckLoad{Dir: root, Pattern: "."})
	if e := entityByID(results, use); !slices.Contains(e.Calls, aRun) || slices.Contains(e.Calls, bRun) {
		t.Fatalf("before: use.Calls = %v, want A.Run only", e.Calls)
	}

	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(strings.Replace(files["a.go"], "type Client = A", "type Client = B", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	results = parseModule(t, root)
	checkModule(t, root, results, CheckLoad{Dir: root, Pattern: "."})
	e := entityByID(results, use)
	if slices.Contains(e.Calls, aRun) || !slices.Contains(e.Calls, bRun) {
		t.Errorf("after: use.Calls = %v, want B.Run and no A.Run", e.Calls)
	}
}
