package code

import (
	"context"
	"log/slog"
	"testing"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semvocab/catalog/cco"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/ontology"
)

func TestResolveMode(t *testing.T) {
	l := New()
	cases := map[string]fusion.ResolveMode{
		"OnEvent":             fusion.ResolveModeSymbol,
		"PlanManager.OnEvent": fusion.ResolveModeSymbol,
		"pkg/comp.go":         fusion.ResolveModePrefix,
		"comp.go":             fusion.ResolveModeSymbol,
		`pkg\comp.go`:         fusion.ResolveModePrefix,
		"where is dispatch":   fusion.ResolveModeNL,
	}
	for q, want := range cases {
		if got := l.ResolveMode(q); got != want {
			t.Errorf("ResolveMode(%q) = %v; want %v", q, got, want)
		}
	}
}

func TestFieldExtraction(t *testing.T) {
	l := New()
	e := &fusion.Entity{Triples: []message.Triple{
		{Predicate: ast.DcTitle, Object: "OnEvent"},
		{Predicate: ast.CodeType, Object: "method"},
		{Predicate: ast.CodePath, Object: "c.go"},
		{Predicate: ast.CodeStartLine, Object: 10},
		{Predicate: ast.CodeEndLine, Object: 20},
	}}
	if l.Label(e) != "OnEvent" || l.Kind(e) != "method" {
		t.Fatalf("label/kind: %q/%q", l.Label(e), l.Kind(e))
	}
	loc := l.Location(e)
	if loc.Path != "c.go" || loc.Lines != [2]int{10, 20} {
		t.Fatalf("location: %+v", loc)
	}
}

// TestHydrate: the lens returns the StorageReference HANDLE built from the body
// triples the producer stamped — never bytes, never a filesystem read (ADR-062).
func TestHydrate(t *testing.T) {
	l := New()
	e := &fusion.Entity{Triples: []message.Triple{
		{Predicate: ast.CodePath, Object: "a.go"},
		{Predicate: ast.CodeBodyStore, Object: "objectstore"},
		{Predicate: ast.CodeBodyKey, Object: "sha256:abc123"},
	}}
	ref, err := l.Hydrate(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if ref == nil || ref.StorageInstance != "objectstore" || ref.Key != "sha256:abc123" {
		t.Fatalf("Hydrate handle = %+v; want objectstore/sha256:abc123", ref)
	}
}

// TestHydrateNoBody: an entity without body triples yields no handle (nil, nil)
// so the engine degrades the node rather than erroring.
func TestHydrateNoBody(t *testing.T) {
	l := New()
	e := &fusion.Entity{Triples: []message.Triple{{Predicate: ast.CodePath, Object: "a.go"}}}
	if ref, err := l.Hydrate(context.Background(), e); ref != nil || err != nil {
		t.Fatalf("Hydrate = (%+v, %v); want (nil, nil)", ref, err)
	}
}

// TestCodeLensViaEngine drives the real fusion engine with the code lens: it
// must return verbatim source (dereferenced from the body store) plus
// callers/callees — the code_context shape.
func TestCodeLensViaEngine(t *testing.T) {
	dispatchBody := "func Dispatch() {\n\tOnEvent()\n}"

	g := fusiontest.NewMemGraph()
	store := fusiontest.NewMemStore()
	store.Set("body:dispatch", dispatchBody)

	dispatch := "o.semsource.golang.s.function.dispatch"
	onEvent := "o.semsource.golang.s.function.onevent"
	g.AddEntity(dispatch, map[string]any{
		ast.DcTitle: "Dispatch", ast.CodeType: "function", ast.CodePath: "svc.go",
		ast.CodeStartLine: 3, ast.CodeEndLine: 5, ontology.ClassPredicate: cco.Algorithm,
		ast.CodeBodyStore: "objectstore", ast.CodeBodyKey: "body:dispatch",
	})
	g.AddEntity(onEvent, map[string]any{
		ast.DcTitle: "OnEvent", ast.CodeType: "function", ast.CodePath: "svc.go",
		ast.CodeStartLine: 7, ast.CodeEndLine: 7, ontology.ClassPredicate: cco.Algorithm,
	})
	g.AddEdge(dispatch, ast.CodeCalls, onEvent)
	g.SetResolve("Dispatch", dispatch)

	engine, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{"objectstore": store}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := engine.Fuse(context.Background(),
		fusion.Request{Query: "Dispatch", Want: []fusion.Want{fusion.WantBody, fusion.WantRelations}},
		New())
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(resp.Nodes))
	}
	n := resp.Nodes[0]
	if n.Name != "Dispatch" || n.Body != dispatchBody {
		t.Fatalf("node body mismatch: name=%q body=%q", n.Name, n.Body)
	}
	if got := n.Relations["callee"]; len(got) != 1 || got[0].Name != "OnEvent" {
		t.Fatalf("expected callee OnEvent, got %+v", n.Relations)
	}
	if n.Class != cco.Algorithm {
		t.Fatalf("expected Algorithm class, got %q", n.Class)
	}
}

// TestCodeLens_ImpactWalksTypeDependencies is the task #43 regression: code_impact
// on a type must surface its subclasses (extends), implementers (implements), and
// referrers (references), and code_context must expose those reverse roles in
// Relations. Before these edges were added to Edges(), impact walked only calls +
// containment, so a class's closure held only its structural containers (file/
// folder/repo), never its semantic dependents.
func TestCodeLens_ImpactWalksTypeDependencies(t *testing.T) {
	g := fusiontest.NewMemGraph()

	base := "o.semsource.python.s.class.baseclient"
	sub := "o.semsource.python.s.class.asyncclient"
	impl := "o.semsource.python.s.class.httptransport"
	ref := "o.semsource.python.s.function.build_client"

	for id, name := range map[string]string{
		base: "BaseClient", sub: "AsyncClient", impl: "HTTPTransport", ref: "build_client",
	} {
		g.AddEntity(id, map[string]any{
			ast.DcTitle: name, ast.CodeType: "class", ast.CodePath: "client.py",
			ast.CodeStartLine: 1, ast.CodeEndLine: 5, ontology.ClassPredicate: cco.Algorithm,
		})
	}
	// Everything depends on BaseClient via a distinct dependency edge.
	g.AddEdge(sub, ast.CodeExtends, base)
	g.AddEdge(impl, ast.CodeImplements, base)
	g.AddEdge(ref, ast.CodeReferences, base)
	g.SetResolve("BaseClient", base)

	engine, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := engine.Fuse(context.Background(),
		fusion.Request{Query: "BaseClient", Want: []fusion.Want{fusion.WantRelations, fusion.WantImpact}},
		New())
	if err != nil {
		t.Fatal(err)
	}

	// Impact = the reverse-dependency closure: all three dependents.
	if resp.Impact == nil || resp.Impact.Nodes != 3 {
		t.Fatalf("expected impact closure of 3 dependents, got %+v", resp.Impact)
	}

	// Relations must expose each reverse role with the right dependent.
	n := resp.Nodes[0]
	for role, want := range map[string]string{
		"extended_by": "AsyncClient", "implemented_by": "HTTPTransport", "referenced_by": "build_client",
	} {
		got := n.Relations[role]
		if len(got) != 1 || got[0].Name != want {
			t.Fatalf("relation %q = %+v; want single %q", role, got, want)
		}
	}
}

// TestCodeLens_ImpactExcludesContainment is the gh#475 (ask #17) regression: a
// structural container (file/folder that CONTAINS the seed) must NOT count as a
// dependent in code_impact, yet must still appear in the relations facet. Per-facet
// edge selection scopes CodeContains to relations+paths only, so the impact closure
// is a pure reverse-dependency set.
func TestCodeLens_ImpactExcludesContainment(t *testing.T) {
	g := fusiontest.NewMemGraph()

	base := "o.semsource.python.s.class.baseclient"
	sub := "o.semsource.python.s.class.asyncclient"
	file := "o.semsource.python.s.file.client-py"

	for id, name := range map[string]string{base: "BaseClient", sub: "AsyncClient", file: "client.py"} {
		g.AddEntity(id, map[string]any{
			ast.DcTitle: name, ast.CodeType: "class", ast.CodePath: "client.py",
			ast.CodeStartLine: 1, ast.CodeEndLine: 5, ontology.ClassPredicate: cco.Algorithm,
		})
	}
	// A real dependent (subclass) AND a structural container of the seed.
	g.AddEdge(sub, ast.CodeExtends, base)
	g.AddEdge(file, ast.CodeContains, base)
	g.SetResolve("BaseClient", base)

	engine, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := engine.Fuse(context.Background(),
		fusion.Request{Query: "BaseClient", Want: []fusion.Want{fusion.WantRelations, fusion.WantImpact}},
		New())
	if err != nil {
		t.Fatal(err)
	}

	// Impact = ONLY the subclass; the containing file is excluded.
	if resp.Impact == nil || resp.Impact.Nodes != 1 {
		t.Fatalf("expected impact closure of 1 (the subclass, not the container), got %+v", resp.Impact)
	}

	// Relations still expose the container role — containment is scoped out of
	// impact, not dropped entirely.
	n := resp.Nodes[0]
	if got := n.Relations["container"]; len(got) != 1 || got[0].Name != "client.py" {
		t.Fatalf("container relation = %+v; want single client.py", got)
	}
	if got := n.Relations["extended_by"]; len(got) != 1 || got[0].Name != "AsyncClient" {
		t.Fatalf("extended_by relation = %+v; want single AsyncClient", got)
	}
}

// TestHandleSeedIsHandle: only a full six-part ID in a code domain is a handle.
// A six-part Java qualified name has a package where the domain sits, so it
// stays a symbol query; a five-part prefix and a docs ID are not code handles.
// spec: fusion-gateway / A full handle resolves as one exact seed
func TestHandleSeedIsHandle(t *testing.T) {
	cases := map[string]bool{
		"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start":    true,
		" acme.semsource-1a2b3c.github-com-acme-svc.java.method.Client-send": true,
		"acme.semsource-1a2b3c.github-com-acme-svc.golang.function":          false,
		"com.example.service.http.Client.send":                               false,
		"acme.semsource-1a2b3c.github-com-acme-svc.web.passage.readme-1":     false,
		"Start": false,
	}
	for q, want := range cases {
		if got := IsHandle(q); got != want {
			t.Errorf("IsHandle(%q) = %v, want %v", q, got, want)
		}
	}
}

// TestCodeLens_ImpactWalksSignatureAndReceiverEdges: a function taking the seed
// (twice, as `a, b T` stores two identical triples), one returning it and a
// method on it are the seed's dependents, each named once under its role; a
// function whose only parameter is a built-in adds nothing, and containment
// stays out of impact. The lens declares these edges for every language;
// code-context restricts them by source language (signature_filter.go, tested
// in processor/code-context). Reused from #655 (PR #691 e0a951a).
// spec: fusion-gateway / Impact walks signature and receiver edges
func TestCodeLens_ImpactWalksSignatureAndReceiverEdges(t *testing.T) {
	cases := []struct {
		lang, kind, seedName string
	}{
		{"golang", "struct", "T"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			g := fusiontest.NewMemGraph()
			p := "o.semsource.s." + tc.lang + "."
			seed := p + tc.kind + "." + tc.seedName
			takes := p + "function.takes"
			gives := p + "function.gives"
			method := p + "method.m"
			builtin := p + "function.counts"
			file := p + "file.x"
			for id, name := range map[string]string{
				seed: tc.seedName, takes: "takes", gives: "gives", method: "m", builtin: "counts", file: "x",
			} {
				g.AddEntity(id, map[string]any{
					ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: "x",
					ast.CodeStartLine: 1, ast.CodeEndLine: 5, ontology.ClassPredicate: cco.Algorithm,
				})
			}
			g.AddEdge(takes, ast.CodeParameter, seed)
			g.AddEdge(takes, ast.CodeParameter, seed)
			g.AddEdge(gives, ast.CodeReturns, seed)
			g.AddEdge(method, ast.CodeReceiver, seed)
			g.AddEdge(builtin, ast.CodeParameter, "builtin:int") // no such entity
			g.AddEdge(file, ast.CodeContains, seed)
			g.SetResolve(tc.seedName, seed)

			engine, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
			if err != nil {
				t.Fatal(err)
			}
			resp, err := engine.Fuse(context.Background(),
				fusion.Request{Query: tc.seedName, Want: []fusion.Want{fusion.WantRelations, fusion.WantImpact}},
				New())
			if err != nil {
				t.Fatal(err)
			}
			if resp.Impact == nil || resp.Impact.Nodes != 3 {
				t.Fatalf("impact = %+v, want a closure of 3 (takes, gives, m; not the file, not counts)", resp.Impact)
			}
			n := resp.Nodes[0]
			for role, want := range map[string]string{"parameter_of": "takes", "returned_by": "gives", "receiver_of": "m"} {
				if got := n.Relations[role]; len(got) != 1 || got[0].Name != want {
					t.Fatalf("relation %q = %+v; want single %q", role, got, want)
				}
			}
		})
	}
}
