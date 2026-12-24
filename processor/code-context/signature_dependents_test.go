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
	"github.com/c360studio/semsource/source/ast/svelte"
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
// spec: fusion-gateway / Impact walks signature and receiver edges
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

// parsedSources holds one Java, one Python and one TypeScript file whose parsers
// store receiver, parameter and return triples. Java's Config is declared twice,
// and the signature means the nested one (#717 case 2).
var parsedSources = map[string]string{
	"a/Server.java": `package a;

class Config {}

class Server {
    static class Config {}
    Config cfg;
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

// nestedID is the ID of the type name nested in outer, which loadParsed leaves
// out when the file declares a top-level type of that name first.
func nestedID(t *testing.T, results []*ast.ParseResult, path, outer, name string) string {
	t.Helper()
	for _, r := range results {
		for _, e := range r.Entities {
			if r.Path == path && e.Name == name && strings.Contains(e.ID, outer+"-"+name) {
				return e.ID
			}
		}
	}
	t.Fatalf("fixture did not yield %s.%s in %s", outer, name, path)
	return ""
}

// parseSources parses each file with its language's parser into one graph.
func parseSources(t *testing.T, files map[string]string) (*fusiontest.MemGraph, map[string]string, []*ast.ParseResult) {
	t.Helper()
	root := writeFixture(t, files)
	parsers := map[string]ast.FileParser{
		".java":   java.NewParser(sigAuthority, "fix", root),
		".py":     python.NewParser(sigAuthority, "fix", root),
		".ts":     ts.NewParser(sigAuthority, "fix", root),
		".svelte": svelte.NewParser(sigAuthority, "fix", root),
	}
	var results []*ast.ParseResult
	for path := range files {
		parser, ok := parsers[filepath.Ext(path)]
		if !ok {
			continue // a config file the parsers read, such as jsconfig.json
		}
		r, err := parser.ParseFile(context.Background(), filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, r)
	}
	g := fusiontest.NewMemGraph()
	return g, loadParsed(t, g, results), results
}

// TestSignatureEdgesNotWalkedFromTypeScript: TypeScript stores parameter and
// return triples (checked first, so the test is not vacuous), but no impact
// dependent, relation or graph edge of those predicates comes from them, at
// either end of the signature.
// spec: fusion-gateway / Impact walks signature and receiver edges
func TestSignatureEdgesNotWalkedFromTypeScript(t *testing.T) {
	g, ids, _ := parseSources(t, parsedSources)
	makeID := mustID(t, ids, "web/a.ts:make")
	for _, pred := range []string{ast.CodeParameter, ast.CodeReturns} {
		nb, _ := g.Neighbors(context.Background(), makeID, []string{pred}, fusion.Outgoing)
		if len(nb.Edges) == 0 {
			t.Fatalf("fixture stores no %s triple on make", pred)
		}
	}
	c := sigComponent(t, g)
	for _, key := range []string{"web/a.ts:make", "web/a.ts:K"} {
		h := mustID(t, ids, key)
		if got := dependentRoles(t, c, h); len(got) > 0 {
			t.Errorf("%s dependents = %v, want none", key, got)
		}
		resp := contextResponse(t, c, h, fusion.WantRelations, fusion.WantGraph)
		for _, n := range resp.Nodes {
			for _, role := range []string{"parameter", "returns", "receiver", "parameter_of", "returned_by", "receiver_of"} {
				if len(n.Relations[role]) > 0 {
					t.Errorf("%s relation %s = %+v, want none", key, role, n.Relations[role])
				}
			}
		}
		if got := signatureEdges(resp.Graph); len(got) > 0 {
			t.Errorf("%s graph signature edges = %v, want none", key, got)
		}
	}
}

// TestImpactDependentsJavaAndPythonSignatures: Java and Python seeds list their
// methods and signature users, on the right one of two same-named types only,
// for each of #717's seven cases. Each case names the declaration its
// signatures mean and the one they must not reach.
// spec: fusion-gateway / Impact walks signature and receiver edges
func TestImpactDependentsJavaAndPythonSignatures(t *testing.T) {
	const (
		basePy  = "class Client: pass\nclass Other: pass\n"
		adapter = "from .base import Client\nclass Client(Client):\n    def clone(self) -> Client: return self\ndef wrap(x: Client) -> Client: return x\n"
	)
	signatures := []string{"parameter_of:get", "returned_by:get"}
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  map[string][]string // "path:name", or "path:Outer.name" for a nested type
	}{
		{"no namesake", map[string]string{"J.java": "class J { J copy(J j) { return j; } }", "c.py": parsedSources["py/a.py"]},
			map[string][]string{
				"J.java:J": {"parameter_of:copy", "receiver_of:copy", "returned_by:copy"},
				"c.py:C":   {"receiver_of:m", "returned_by:build"},
			}},
		{"varargs", map[string]string{"J.java": "class T {}\nclass Job {\n enum Status { NEW }\n Job(Status... initial) {}\n void update(Status... states) {}\n void single(Status state) {}\n void array(Status[] states) {}\n <T> void add(T... xs) {}\n}"},
			map[string][]string{
				"J.java:Status": {"parameter_of:Job", "parameter_of:array", "parameter_of:single", "parameter_of:update"},
				"J.java:T":      {},
			}},
		{"case 2", map[string]string{"S.java": parsedSources["a/Server.java"]}, map[string][]string{
			"S.java:Server.Config": {"parameter_of:copy", "referenced_by:cfg", "returned_by:copy"},
			"S.java:Config":        {},
		}},
		{"case 3", map[string]string{"S.java": "class Node {}\nclass Base { static class Node {} }\nclass Sub extends Base { Node get(Node n) { return n; } }"},
			map[string][]string{"S.java:Base.Node": signatures, "S.java:Node": {}}},
		{"case 4", map[string]string{
			"Base.java": "public class Base { public static class Node {} }",
			"Sub.java":  "class Node {}\npublic class Sub extends Base { Node get(Node n) { return n; } }",
		}, map[string][]string{"Base.java:Node": signatures, "Sub.java:Node": {}}},
		{"case 1", map[string]string{"base.py": basePy, "adapter.py": adapter}, map[string][]string{
			"adapter.py:Client": {"receiver_of:clone"}, "base.py:Client": {"extended_by:Client"},
		}},
		{"case 7", map[string]string{"base.py": basePy, "adapter.py": "from __future__ import annotations\n" + adapter}, map[string][]string{
			"adapter.py:Client": {"receiver_of:clone"}, "base.py:Client": {"extended_by:Client"},
		}},
		{"case 5", map[string]string{"base.py": basePy, "m.py": "from .base import Other\nOther = int\ndef alias(x: Other) -> Other: return x\n"},
			map[string][]string{"base.py:Other": {}}},
		{"case 6", map[string]string{"m.py": "class Config: pass\nclass Server:\n    class Config: pass\n    def copy(self, c: Config) -> Config: return c\n"},
			map[string][]string{"m.py:Config": {}, "m.py:Server": {"receiver_of:copy"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, ids, results := parseSources(t, tc.files)
			c := sigComponent(t, g)
			for key, want := range tc.want {
				path, name, _ := strings.Cut(key, ":")
				h := ids[key]
				if outer, inner, nested := strings.Cut(name, "."); nested {
					h = nestedID(t, results, path, outer, inner)
				}
				if h == "" {
					t.Fatalf("fixture did not yield %s; got %v", key, ids)
				}
				if got := dependentRoles(t, c, h); !slices.Equal(got, want) {
					t.Errorf("%s dependents = %v, want %v", key, got, want)
				}
			}
		})
	}
}

// TestGraphProjectionKeepsOtherEdgesEvidenceAndTruncation: on both ends of the
// TypeScript make signature the gateway's projection is the engine's own projection
// minus exactly the edges of the three governed predicates: every other edge,
// with its evidence, and the truncation mark are unchanged. The engine's
// projection (read without the gateway) is the reference, and it must hold a
// signature edge for the comparison to mean anything.
// spec: fusion-gateway / Impact walks signature and receiver edges
func TestGraphProjectionKeepsOtherEdgesEvidenceAndTruncation(t *testing.T) {
	g, ids, _ := parseSources(t, parsedSources)
	c := sigComponent(t, g)
	raw, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"web/a.ts:make", "web/a.ts:K"} {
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
// spec: fusion-gateway / Impact walks signature and receiver edges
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

// TestSignatureClientJudgesTheTripleSubject: the source rule reads the
// edge's source, the triple's subject: the queried ID on an outgoing read and
// each edge's target on an incoming one, whatever the far end's language.
// Synthetic IDs isolate the rule; every other predicate passes untouched.
// spec: fusion-gateway / Impact walks signature and receiver edges
func TestSignatureClientJudgesTheTripleSubject(t *testing.T) {
	const (
		goFn   = "acme.p.s.golang.function.F"
		goType = "acme.p.s.golang.struct.T"
		tsFn   = "acme.p.s.typescript.method.m"
		tsCls  = "acme.p.s.typescript.class.C"
	)
	g := fusiontest.NewMemGraph()
	for _, id := range []string{goFn, goType, tsFn, tsCls} {
		g.AddEntity(id, map[string]any{ast.DcTitle: id})
	}
	g.AddEdge(goFn, ast.CodeParameter, tsCls)   // Go source, TypeScript target: kept
	g.AddEdge(tsFn, ast.CodeReturns, goType)    // TypeScript source, Go target: dropped
	g.AddEdge(tsFn, ast.CodeReferences, goType) // not governed: kept
	c := signatureClient{g}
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
		{tsCls, fusion.Incoming, []string{ast.CodeParameter + " " + goFn}},
		{goType, fusion.Incoming, []string{ast.CodeReferences + " " + tsFn}},
		{goFn, fusion.Outgoing, []string{ast.CodeParameter + " " + tsCls}},
		{tsFn, fusion.Outgoing, []string{ast.CodeReferences + " " + goType}},
	} {
		if got := read(tc.id, tc.dir); !slices.Equal(got, tc.want) {
			t.Errorf("Neighbors(%s, %v) = %v, want %v", tc.id, tc.dir, got, tc.want)
		}
	}
}
