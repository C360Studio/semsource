package codecontext

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/ast/java"
	"github.com/c360studio/semsource/source/ast/python"
	"github.com/c360studio/semsource/source/ast/ts"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// sigAuthority is the authority every fixture parses under.
var sigAuthority = entityid.Authority{Org: "acme", Platform: "test-platform"}

// writeFixture writes files under a fresh root and returns it.
func writeFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// loadParsed stores parsed entities as graph-ingest would: each entity with its
// display facts, and each lens-predicate triple with an entity-ID object both
// as an indexed edge and as the subject's own triple (with provenance, so a
// graph projection carries evidence). It returns entity IDs by "path:name",
// the first declaration of a name in a file winning (a top-level type before a
// nested one of the same name).
func loadParsed(t *testing.T, g *fusiontest.MemGraph, results []*ast.ParseResult) map[string]string {
	t.Helper()
	var preds []string
	for _, s := range code.New().Edges() {
		preds = append(preds, s.Predicate)
	}
	ids := map[string]string{}
	for _, r := range results {
		for _, e := range r.Entities {
			if _, seen := ids[r.Path+":"+e.Name]; !seen {
				ids[r.Path+":"+e.Name] = e.ID
			}
			g.AddEntity(e.ID, map[string]any{
				ast.DcTitle: e.Name, ast.CodeType: string(e.Type), ast.CodePath: r.Path,
				ast.CodeStartLine: e.StartLine, ast.CodeEndLine: e.EndLine,
			})
		}
	}
	for _, r := range results {
		for _, e := range r.Entities {
			for _, tr := range e.Triples() {
				obj, ok := tr.Object.(string)
				if !ok || !slices.Contains(preds, tr.Predicate) {
					continue
				}
				g.AddEdge(tr.Subject, tr.Predicate, obj)
				g.AddTriple(message.Triple{Subject: tr.Subject, Predicate: tr.Predicate, Object: obj, Source: "ast"})
			}
		}
	}
	return ids
}

// mustID returns ids[key], failing when the fixture did not yield it.
func mustID(t *testing.T, ids map[string]string, key string) string {
	t.Helper()
	if ids[key] == "" {
		t.Fatalf("fixture did not yield %s; got %v", key, ids)
	}
	return ids[key]
}

// sigComponent builds a running code gateway over g the way Start does.
func sigComponent(t *testing.T, g fusion.RetrievalClient) *Component {
	t.Helper()
	c := &Component{
		name: "code-context", lensKind: "code", subjectRoot: "code.v1.",
		graph: g, logger: slog.Default(), running: true, startTime: time.Now(),
	}
	if err := c.buildEngines(fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default()); err != nil {
		t.Fatal(err)
	}
	return c
}

// dependentRoles asks the impact route for handle's dependents and returns them
// as sorted role:name.
func dependentRoles(t *testing.T, c *Component, handle string) []string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"query": handle, "dependents": map[string]any{}})
	raw, err := c.serve(context.Background(), "impact", body)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Dependents map[string]struct {
			Entries []struct{ Role, Name string } `json:"entries"`
		} `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, e := range out.Dependents[handle].Entries {
		got = append(got, e.Role+":"+e.Name)
	}
	slices.Sort(got)
	return got
}

// contextResponse asks the context route for handle with wants.
func contextResponse(t *testing.T, c *Component, handle string, wants ...fusion.Want) fusion.Response {
	t.Helper()
	body, _ := json.Marshal(fusion.Request{Query: handle, Want: wants})
	raw, err := c.serve(context.Background(), "context", body)
	if err != nil {
		t.Fatal(err)
	}
	return decodeResp(t, raw)
}

// signatureEdges lists a projection's edges of the three governed predicates
// as "predicate source->target".
func signatureEdges(g *fusion.GraphProjection) []string {
	var out []string
	if g == nil {
		return out
	}
	for _, e := range g.Edges {
		switch e.Predicate {
		case ast.CodeParameter, ast.CodeReturns, ast.CodeReceiver:
			out = append(out, e.Predicate+" "+e.Source+"->"+e.Target)
		}
	}
	slices.Sort(out)
	return out
}

// goSignatureFiles is one Go package: a struct T with a referencing struct, a
// function returning *T, one taking two T, a method on T, an interface I taken
// plainly by P and, unlinked by design (#671), variadically by V and as a map
// value by Mp; a generic Box, Identity and Echo whose T is a type parameter;
// and two build variants each declaring Platform with one method.
var goSignatureFiles = map[string]string{
	"go.mod": "module example.com/fix\n\ngo 1.22\n",
	"fix.go": `package fix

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

type Box[T any] struct{ v T }

func Identity[T any](v T) T { return v }

func (b Box[T]) Echo(v T) T { return v }

func (b *(Box[(T)])) ParenEcho(v T) T { return v }
`,
	"impl_darwin.go": "package fix\n\ntype Platform struct{}\n\nfunc (Platform) Ondarwin() {}\n",
	"impl_linux.go":  "package fix\n\ntype Platform struct{}\n\nfunc (Platform) Onlinux() {}\n",
}

// TestImpactDependentsGoSignaturesAndReceivers: parsed Go source gives the
// struct T its returning function, its two-parameter taker (once) and its
// method beside the referencing struct, and nothing from the generic Box,
// Identity, Echo or ParenEcho, whose T is a type parameter; the interface I gets its
// plain-parameter taker only (the variadic and map takers are #671); the generic
// Box gets its own methods (#759); each
// build variant's Platform gets only its own file's method. Expected lists are
// written from the fixture by hand.
// spec: fusion-gateway / Impact walks Go signature and receiver edges
// spec: fusion-gateway / Go interface dependents disclose what the index omits
func TestImpactDependentsGoSignaturesAndReceivers(t *testing.T) {
	root := writeFixture(t, goSignatureFiles)
	results, err := golang.NewParser(sigAuthority, "fix", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	g := fusiontest.NewMemGraph()
	ids := loadParsed(t, g, results)
	c := sigComponent(t, g)
	for _, tc := range []struct {
		key  string
		want []string
	}{
		{"fix.go:T", []string{"parameter_of:G", "receiver_of:M", "referenced_by:Holder", "returned_by:F"}},
		{"fix.go:I", []string{"parameter_of:P"}},
		{"fix.go:Box", []string{"receiver_of:Echo", "receiver_of:ParenEcho"}},
		{"impl_darwin.go:Platform", []string{"receiver_of:Ondarwin"}},
		{"impl_linux.go:Platform", []string{"receiver_of:Onlinux"}},
	} {
		if got := dependentRoles(t, c, mustID(t, ids, tc.key)); !slices.Equal(got, tc.want) {
			t.Errorf("%s dependents = %v, want %v", tc.key, got, tc.want)
		}
	}
}

// nonGoFiles holds one Java, one Python and one TypeScript file whose parsers
// store receiver, parameter and return triples, the Java ones bound to the
// top-level Config although the signature means Server.Config (#717 case 2).
var nonGoFiles = map[string]string{
	"a/Server.java": `package a;

class Config {}

class Server {
    static class Config {}
    Config copy(Config c) { return c; }
}
`,
	"py/a.py": `class C:
    def m(self) -> int:
        return 1

def build() -> C:
    return C()
`,
	"web/a.ts": `export class K {}

export function make(x: K): K { return x; }
`,
}

// parseNonGo parses nonGoFiles with their own parsers into one graph.
func parseNonGo(t *testing.T) (*fusiontest.MemGraph, map[string]string) {
	t.Helper()
	root := writeFixture(t, nonGoFiles)
	ctx := context.Background()
	var results []*ast.ParseResult
	for path, parse := range map[string]func(string) (*ast.ParseResult, error){
		"a/Server.java": func(p string) (*ast.ParseResult, error) {
			return java.NewParser(sigAuthority, "fix", root).ParseFile(ctx, p)
		},
		"py/a.py": func(p string) (*ast.ParseResult, error) {
			return python.NewParser(sigAuthority, "fix", root).ParseFile(ctx, p)
		},
		"web/a.ts": func(p string) (*ast.ParseResult, error) {
			return ts.NewParser(sigAuthority, "fix", root).ParseFile(ctx, p)
		},
	} {
		r, err := parse(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, r)
	}
	g := fusiontest.NewMemGraph()
	ids := loadParsed(t, g, results)
	if top := ids["a/Server.java:Config"]; top == "" || strings.Contains(top, "Server-Config") {
		t.Fatalf("a/Server.java:Config = %q, want the top-level Config", top)
	}
	return g, ids
}

// nonGoHandles names both ends of each non-Go signature in nonGoFiles.
var nonGoHandles = []string{
	"a/Server.java:copy", "a/Server.java:Config", "py/a.py:build", "py/a.py:C", "py/a.py:m", "web/a.ts:make", "web/a.ts:K",
}

// TestSignatureEdgesNotWalkedOutsideGo: Java, Python and TypeScript store
// receiver, parameter and return triples (checked first, so the test is not
// vacuous), but no impact dependent, relation or graph edge of those
// predicates comes from them, at either end of each signature.
// spec: fusion-gateway / Impact walks Go signature and receiver edges
func TestSignatureEdgesNotWalkedOutsideGo(t *testing.T) {
	g, ids := parseNonGo(t)
	copyID, build := mustID(t, ids, "a/Server.java:copy"), mustID(t, ids, "py/a.py:build")
	for _, probe := range []struct{ id, pred string }{
		{copyID, ast.CodeParameter}, {copyID, ast.CodeReturns}, {build, ast.CodeReturns},
		{mustID(t, ids, "py/a.py:m"), ast.CodeReceiver}, {mustID(t, ids, "web/a.ts:make"), ast.CodeParameter},
	} {
		nb, _ := g.Neighbors(context.Background(), probe.id, []string{probe.pred}, fusion.Outgoing)
		if len(nb.Edges) == 0 {
			t.Fatalf("fixture stores no %s triple on %s", probe.pred, probe.id)
		}
	}
	c := sigComponent(t, g)
	for _, key := range nonGoHandles {
		h := mustID(t, ids, key)
		for _, role := range dependentRoles(t, c, h) {
			name, _, _ := strings.Cut(role, ":")
			switch name {
			case "parameter_of", "returned_by", "receiver_of":
				t.Errorf("%s dependent %s, want no signature or receiver role outside Go", key, role)
			}
		}
		resp := contextResponse(t, c, h, fusion.WantRelations, fusion.WantGraph)
		for _, n := range resp.Nodes {
			for _, role := range []string{"parameter", "returns", "receiver", "parameter_of", "returned_by", "receiver_of"} {
				if len(n.Relations[role]) > 0 {
					t.Errorf("%s relation %s = %+v, want none outside Go", key, role, n.Relations[role])
				}
			}
		}
		if got := signatureEdges(resp.Graph); len(got) > 0 {
			t.Errorf("%s graph signature edges = %v, want none outside Go", key, got)
		}
	}
}

// TestGraphProjectionKeepsOtherEdgesEvidenceAndTruncation: on both ends of the
// Java copy signature the gateway's projection is the engine's own projection
// minus exactly the edges of the three governed predicates: every other edge,
// with its evidence, and the truncation mark are unchanged. The engine's
// projection (read without the gateway) is the reference, and it must hold a
// signature edge for the comparison to mean anything.
// spec: fusion-gateway / Impact walks Go signature and receiver edges
func TestGraphProjectionKeepsOtherEdgesEvidenceAndTruncation(t *testing.T) {
	g, ids := parseNonGo(t)
	c := sigComponent(t, g)
	raw, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a/Server.java:copy", "a/Server.java:Config"} {
		h := mustID(t, ids, key)
		g.SetResolve(h, h)
		ref, err := raw.Fuse(context.Background(), fusion.Request{Query: h, Want: []fusion.Want{fusion.WantGraph}}, code.New())
		if err != nil || ref.Graph == nil {
			t.Fatalf("%s reference projection: %v %+v", key, err, ref.Graph)
		}
		if len(signatureEdges(ref.Graph)) == 0 {
			t.Fatalf("%s reference projection has no signature edge; the comparison would be vacuous", key)
		}
		var want []fusion.GraphEdge
		for _, e := range ref.Graph.Edges {
			if e.Predicate != ast.CodeParameter && e.Predicate != ast.CodeReturns && e.Predicate != ast.CodeReceiver {
				want = append(want, e)
			}
		}
		got := contextResponse(t, c, h, fusion.WantGraph).Graph
		if got == nil {
			t.Fatalf("%s: no graph projection", key)
		}
		if !reflect.DeepEqual(got.Edges, want) {
			t.Errorf("%s edges = %+v, want the reference minus signature edges %+v", key, got.Edges, want)
		}
		if got.Truncated != ref.Graph.Truncated || !reflect.DeepEqual(got.Nodes, ref.Graph.Nodes) {
			t.Errorf("%s nodes or truncation changed: got %+v / %v, want %+v / %v", key, got.Nodes, got.Truncated, ref.Graph.Nodes, ref.Graph.Truncated)
		}
	}
}

// TestGraphProjectionShowsGoSignatureEdges: the Go positive control. F's
// projection has its outgoing returns edge to T, G's its parameter edge, M's
// its receiver edge, and T's projection has all three incoming.
// spec: fusion-gateway / Impact walks Go signature and receiver edges
func TestGraphProjectionShowsGoSignatureEdges(t *testing.T) {
	root := writeFixture(t, goSignatureFiles)
	results, err := golang.NewParser(sigAuthority, "fix", root).ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	g := fusiontest.NewMemGraph()
	ids := loadParsed(t, g, results)
	c := sigComponent(t, g)
	tID, f, gg, m := mustID(t, ids, "fix.go:T"), mustID(t, ids, "fix.go:F"), mustID(t, ids, "fix.go:G"), mustID(t, ids, "fix.go:M")
	returns := ast.CodeReturns + " " + f + "->" + tID
	param := ast.CodeParameter + " " + gg + "->" + tID
	recv := ast.CodeReceiver + " " + m + "->" + tID
	for _, tc := range []struct {
		handle string
		want   []string
	}{
		{f, []string{returns}},
		{gg, []string{param}},
		{m, []string{recv}},
		{tID, []string{param, recv, returns}},
	} {
		want := slices.Clone(tc.want)
		slices.Sort(want)
		if got := signatureEdges(contextResponse(t, c, tc.handle, fusion.WantGraph).Graph); !slices.Equal(got, want) {
			t.Errorf("%s graph signature edges = %v, want %v", tc.handle, got, want)
		}
	}
}

// TestGoSignatureClientJudgesTheTripleSubject: the Go-source rule reads the
// edge's source, the triple's subject: the queried ID on an outgoing read and
// each edge's target on an incoming one, whatever the far end's language.
// Synthetic IDs isolate the rule; every other predicate passes untouched.
// spec: fusion-gateway / Impact walks Go signature and receiver edges
func TestGoSignatureClientJudgesTheTripleSubject(t *testing.T) {
	const (
		goFn    = "acme.p.s.golang.function.F"
		goType  = "acme.p.s.golang.struct.T"
		javaFn  = "acme.p.s.java.method.m"
		javaCls = "acme.p.s.java.class.C"
	)
	g := fusiontest.NewMemGraph()
	for _, id := range []string{goFn, goType, javaFn, javaCls} {
		g.AddEntity(id, map[string]any{ast.DcTitle: id})
	}
	g.AddEdge(goFn, ast.CodeParameter, javaCls)   // Go source, Java target: kept
	g.AddEdge(javaFn, ast.CodeReturns, goType)    // Java source, Go target: dropped
	g.AddEdge(javaFn, ast.CodeReferences, goType) // not governed: kept
	c := goSignatureClient{g}
	read := func(id string, dir fusion.Direction) []string {
		nb, err := c.Neighbors(context.Background(), id, []string{ast.CodeParameter, ast.CodeReturns, ast.CodeReferences}, dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range nb.Edges {
			out = append(out, e.Predicate+" "+e.Target)
		}
		slices.Sort(out)
		return out
	}
	for _, tc := range []struct {
		id   string
		dir  fusion.Direction
		want []string
	}{
		{javaCls, fusion.Incoming, []string{ast.CodeParameter + " " + goFn}},
		{goType, fusion.Incoming, []string{ast.CodeReferences + " " + javaFn}},
		{goFn, fusion.Outgoing, []string{ast.CodeParameter + " " + javaCls}},
		{javaFn, fusion.Outgoing, []string{ast.CodeReferences + " " + goType}},
	} {
		if got := read(tc.id, tc.dir); !slices.Equal(got, tc.want) {
			t.Errorf("Neighbors(%s, %v) = %v, want %v", tc.id, tc.dir, got, tc.want)
		}
	}
}
