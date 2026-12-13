package codecontext

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// signatureFixture is one Go file: a struct T with a referencing struct and a
// method, functions that return and take T, and Identity and Box.Echo, whose
// type parameter T shadows the struct; and an interface I taken plainly by P,
// variadically by V and as a map value by Mp.
const signatureFixture = `package fix

type T struct{ N int }

type Holder struct{ t T }

func F() *T { return &T{} }

func G(a, b T) {}

func (t *T) M() {}

type I interface{ Do() }

func P(i I) {}

func V(xs ...I) {}

func Mp(m map[string]I) {}

func B(n int) {}

func Identity[T any](v T) T { return v }

type Box[A any] struct{}

func (b Box[T]) Echo(v T) T { return v }
`

// parsedGraph parses the fixture with the Go parser and loads its entities and
// relationship triples into a MemGraph, as graph-ingest would store them.
func parsedGraph(t *testing.T) (*fusiontest.MemGraph, map[string]string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/fix\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "fix.go")
	if err := os.WriteFile(path, []byte(signatureFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := golang.NewParser(entityid.Authority{Org: "acme", Platform: "test-platform"}, "fix", root).
		ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	// Every relationship predicate the parser stores, not only the ones the lens
	// walks, so a dropped spec is tested against edges that really exist.
	preds := []string{
		ast.CodeCalls, ast.CodeContains, ast.CodeExtends, ast.CodeImplements, ast.CodeReferences, ast.CodeEmbeds,
		ast.CodeParameter, ast.CodeReturns, ast.CodeReceiver,
	}
	g := fusiontest.NewMemGraph()
	ids := map[string]string{}
	for _, e := range res.Entities {
		ids[e.Name] = e.ID
		g.AddEntity(e.ID, map[string]any{
			ast.DcTitle: e.Name, ast.CodeType: string(e.Type), ast.CodePath: "fix.go", ast.CodeStartLine: e.StartLine,
		})
	}
	for _, e := range res.Entities {
		for _, tr := range e.Triples() {
			if obj, ok := tr.Object.(string); ok && slices.Contains(preds, tr.Predicate) {
				g.AddEdge(tr.Subject, tr.Predicate, obj)
			}
		}
	}
	return g, ids
}

// roleNames lists a seed's dependents as role:name.
func roleNames(t *testing.T, g *fusiontest.MemGraph, seed string) []string {
	t.Helper()
	resp := fusion.Response{Nodes: []fusion.Node{{Name: "seed", Handle: seed}}}
	d := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 25})[seed]
	var got []string
	for _, e := range d.Entries {
		got = append(got, e.Role+":"+e.Name)
	}
	slices.Sort(got)
	return got
}

// TestImpactDependentsGoReceiversOnly: parsed Go source gives the struct T its
// method M under receiver_of beside the existing referencing struct, and no
// parameter_of or returned_by entry, although the parser stores parameter and
// returns edges from F, G, Identity and Echo to T (the last two only because
// their type parameter T shadows the struct, #718). The interface I gets no
// dependent from its takers. Expected lists are written from the fixture by hand.
// spec: fusion-gateway / Impact walks receiver edges
func TestImpactDependentsGoReceiversOnly(t *testing.T) {
	g, ids := parsedGraph(t)
	for _, name := range []string{"T", "I", "Identity", "Echo"} {
		if ids[name] == "" {
			t.Fatalf("fixture did not yield %s; got %v", name, ids)
		}
	}
	stored := 0
	for _, src := range []string{"F", "G", "Identity", "Echo"} {
		n, _ := g.Neighbors(context.Background(), ids[src], []string{ast.CodeParameter, ast.CodeReturns}, fusion.Outgoing)
		for _, e := range n.Edges {
			if e.Target == ids["T"] {
				stored++
			}
		}
	}
	if stored < 4 { // F returns T; G takes T; Identity and Echo take and return the shadowing T
		t.Fatalf("parser stored %d parameter/returns edges to T, want at least 4; the guard below would be vacuous", stored)
	}
	if got, want := roleNames(t, g, ids["T"]), []string{"receiver_of:M", "referenced_by:Holder"}; !slices.Equal(got, want) {
		t.Fatalf("T dependents = %v, want %v", got, want)
	}
	if got := roleNames(t, g, ids["I"]); len(got) != 0 {
		t.Fatalf("I dependents = %v, want none (parameter edges stay unwalked)", got)
	}
}
