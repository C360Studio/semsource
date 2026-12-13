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

// signatureFixture is one Go file: a struct T with a referencing struct, a
// function taking two T, one returning *T, a method on T, and an interface I
// taken plainly by P and, unlinked by design (#671), variadically by V and as a
// map value by Mp.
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
`

// parsedGraph parses the fixture with the Go parser and loads its entities and
// the lens's edge triples into a MemGraph, as graph-ingest would store them.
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
	var preds []string
	for _, s := range code.New().Edges() {
		preds = append(preds, s.Predicate)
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

// TestImpactDependentsGoSignaturesAndReceivers: parsed Go source gives the
// struct T its returning function, its two-parameter taker (once) and its
// method beside the existing referencing struct, and gives the interface I its
// plain-parameter taker only: the variadic and map-valued takers and the
// built-in-only function stay unlinked, which is why the interface note keeps
// its signature clause. Expected lists are written from the fixture by hand.
// spec: fusion-gateway / Impact walks signature and receiver edges
// spec: fusion-gateway / Go interface dependents disclose what the index omits
func TestImpactDependentsGoSignaturesAndReceivers(t *testing.T) {
	g, ids := parsedGraph(t)
	for _, name := range []string{"T", "I"} {
		if ids[name] == "" {
			t.Fatalf("fixture did not yield %s; got %v", name, ids)
		}
	}
	if got, want := roleNames(t, g, ids["T"]), []string{
		"parameter_of:G", "receiver_of:M", "referenced_by:Holder", "returned_by:F",
	}; !slices.Equal(got, want) {
		t.Fatalf("T dependents = %v, want %v", got, want)
	}
	if got, want := roleNames(t, g, ids["I"]), []string{"parameter_of:P"}; !slices.Equal(got, want) {
		t.Fatalf("I dependents = %v, want %v (variadic and map takers are #671)", got, want)
	}
}
