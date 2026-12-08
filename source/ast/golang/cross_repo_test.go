package golang

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

var crossAuth = entityid.Authority{Org: "acme", Platform: "test"}

// writePeerTree writes files (root-relative path -> source) under root.
func writePeerTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// indexPeer parses every Go file of root with its own parser and returns the
// results and the View that pass publishes. drop lists root-relative files
// and dirs the pass does not parse at all; a parsed file whose symbols are
// not published (a cap, the fold) is exercised in processor/ast-source.
func indexPeer(t *testing.T, project, root string, drop ...string) ([]*ast.ParseResult, *View) {
	t.Helper()
	p := NewParser(crossAuth, project, root)
	mod := rootModule(t, root)
	p.SetPeers(nil, mod) // the pass's module claim, read before its walk
	var results []*ast.ParseResult
	walk := ast.WithWalkScope(context.Background()) // a pass's parses carry their declarations
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, d := range drop {
			if rel == d || strings.HasPrefix(rel, d+"/") {
				return nil
			}
		}
		r, err := p.ParseFile(walk, path)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		results = append(results, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return results, p.BuildView(results, mod)
}

// rootModule is the pass's claim: the module path root's go.mod declares.
func rootModule(t *testing.T, root string) string {
	t.Helper()
	mod, err := ReadRootModule(root)
	if err != nil {
		t.Fatal(err)
	}
	return mod
}

// servedBy is the owning source's lookup over views: the one view whose
// module path equals or slash-prefixes the import path.
func servedBy(views ...*View) PeerLookup {
	return func(importPath string) *PeerPackage {
		var owner *View
		for _, v := range views {
			if v == nil || (importPath != v.ModulePath && !strings.HasPrefix(importPath, v.ModulePath+"/")) {
				continue
			}
			if owner != nil {
				return nil
			}
			owner = v
		}
		if owner == nil {
			return nil
		}
		return owner.Packages[importPath]
	}
}

// peerCallsOf parses rel under root with peers and returns the calls of the
// entity id.
func peerCallsOf(t *testing.T, project, root, rel, id string, peers PeerLookup) []string {
	t.Helper()
	p := NewParser(crossAuth, project, root)
	p.SetPeers(peers, rootModule(t, root))
	r, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Entities {
		if e.ID == id {
			return e.Calls
		}
	}
	t.Fatalf("%s declares no %s", rel, id)
	return nil
}

func peerMethod(project, recv, name, rel string) string {
	return ast.NewScopedCodeEntity(crossAuth, "golang", project, ast.TypeMethod, []string{recv}, name, rel).ID
}

func peerFunction(project, name, rel string) string {
	return ast.NewCodeEntity(crossAuth, "golang", project, ast.TypeFunction, name, rel).ID
}

// publishedID returns the ID of the entity the peer's pass published under
// name and type, failing unless exactly one exists.
func publishedID(t *testing.T, results []*ast.ParseResult, typ ast.CodeEntityType, name string) string {
	t.Helper()
	var ids []string
	for _, r := range results {
		for _, e := range r.Entities {
			if e.Type == typ && e.Name == name {
				ids = append(ids, e.ID)
			}
		}
	}
	if len(ids) != 1 {
		t.Fatalf("peer published %v for %s %s, want one", ids, typ, name)
	}
	return ids[0]
}

const engineClient = `package natsclient

type Client struct{}

func (c *Client) SubscribeForRequests() {}

func NewClient() *Client { return &Client{} }
`

func engineTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{
		"go.mod":                 "module example.org/engine\n",
		"natsclient/client.go":   engineClient,
		"natsclient/twice_a.go":  "//go:build linux\n\npackage natsclient\n\nfunc Twice() {}\n",
		"natsclient/twice_b.go":  "//go:build !linux\n\npackage natsclient\n\nfunc Twice() {}\n",
		"natsclient/capped.go":   "package natsclient\n\nfunc Capped() {}\n",
		"hidden/hidden.go":       "package hidden\n\nfunc Hidden() {}\n",
		"nested/go.mod":          "module example.org/engine/nested\n",
		"nested/nested.go":       "package nested\n\nfunc Nested() {}\n",
		"natsclient/internal.go": "package natsclient\n\nfunc (c *Client) Close() {}\n",
	})
	return root
}

const appComponent = `package component

import (
	"example.org/engine/hidden"
	"example.org/engine/natsclient"
	"example.org/engine/nested"
)

// Client is the app's own type of the same name as the engine's.
type Client struct{}

func (c *Client) SubscribeForRequests() {}

type Component struct {
	client *natsclient.Client
}

func (c *Component) subscribeVerb() {
	c.client.SubscribeForRequests()
}

func build() {
	natsclient.NewClient()
}

func viaLocal() {
	c := natsclient.NewClient()
	c.SubscribeForRequests()
}

func guards() {
	natsclient.Gone()
	natsclient.Twice()
	natsclient.Capped()
	hidden.Hidden()
	nested.Nested()
}
`

// TestCrossRepositoryCalls: calls into another indexed repository's root
// module link to the IDs that repository's pass published, and to nothing it
// did not publish.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestCrossRepositoryCalls(t *testing.T) {
	engine := engineTree(t)
	engineResults, view := indexPeer(t, "engine", engine, "natsclient/capped.go", "hidden")
	app := t.TempDir()
	writePeerTree(t, app, map[string]string{
		"go.mod":                 "module example.org/app\n",
		"component/component.go": appComponent,
	})
	const rel = "component/component.go"
	peers := servedBy(view)

	t.Run("method_through_field", func(t *testing.T) {
		want := publishedID(t, engineResults, ast.TypeMethod, "SubscribeForRequests")
		got := peerCallsOf(t, "app", app, rel, peerMethod("app", "Component", "subscribeVerb", rel), peers)
		if !slices.Contains(got, want) {
			t.Fatalf("subscribeVerb calls %v, want the engine's published %s", got, want)
		}
		if slices.Contains(got, peerMethod("app", "Client", "SubscribeForRequests", rel)) {
			t.Fatalf("subscribeVerb reached the app's own Client: %v", got)
		}
	})

	t.Run("package_function_unique", func(t *testing.T) {
		want := publishedID(t, engineResults, ast.TypeFunction, "NewClient")
		got := peerCallsOf(t, "app", app, rel, peerFunction("app", "build", rel), peers)
		if !slices.Equal(got, []string{want}) {
			t.Fatalf("build calls %v, want [%s]", got, want)
		}
	})

	t.Run("peer_constructor_same_named_type", func(t *testing.T) {
		want := publishedID(t, engineResults, ast.TypeMethod, "SubscribeForRequests")
		got := peerCallsOf(t, "app", app, rel, peerFunction("app", "viaLocal", rel), peers)
		if !slices.Contains(got, want) {
			t.Fatalf("viaLocal calls %v, want the engine's %s", got, want)
		}
		if slices.Contains(got, peerMethod("app", "Client", "SubscribeForRequests", rel)) {
			t.Fatalf("the engine constructor's *Client was captured by the app's Client: %v", got)
		}
	})

	t.Run("no_edge_without_an_admitted_target", func(t *testing.T) {
		got := peerCallsOf(t, "app", app, rel, peerFunction("app", "guards", rel), peers)
		for _, c := range got {
			if strings.Contains(c, ".engine.") || strings.Contains(c, "engine-nested") {
				t.Errorf("guards gained an edge into the engine: %s", c)
			}
		}
		for _, name := range []string{"natsclient.Gone", "natsclient.Twice", "natsclient.Capped", "hidden.Hidden", "nested.Nested"} {
			want := "external:example.org/engine/" + name
			if !slices.Contains(got, want) {
				t.Errorf("guards calls %v, want %s kept external", got, want)
			}
		}
	})

	t.Run("no_peers_resolves_as_before", func(t *testing.T) {
		got := peerCallsOf(t, "app", app, rel, peerMethod("app", "Component", "subscribeVerb", rel), nil)
		if len(got) != 0 {
			t.Fatalf("without peers subscribeVerb calls %v, want none", got)
		}
		got = peerCallsOf(t, "app", app, rel, peerFunction("app", "build", rel), nil)
		if !slices.Equal(got, []string{"external:example.org/engine/natsclient.NewClient"}) {
			t.Fatalf("without peers build calls %v", got)
		}
	})
}

// TestCrossRepositoryCalls_PrefixInferredDirIsNotLocal: a caller module
// example.org/sdk with no v2/ directory imports a separately indexed module
// example.org/sdk/v2. The directory its module prefix infers holds no package,
// so the peer's admitted package resolves the function, the constructor's
// result and its method; a local v2/ package keeps the local result even when
// it lacks the symbol (judge ruling 7461488068).
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestCrossRepositoryCalls_PrefixInferredDirIsNotLocal(t *testing.T) {
	v2 := t.TempDir()
	writePeerTree(t, v2, map[string]string{
		"go.mod":    "module example.org/sdk/v2\n",
		"client.go": "package sdkv2\n\ntype Client struct{}\n\nfunc (c *Client) Close() {}\n\nfunc NewClient() *Client { return &Client{} }\n",
	})
	v2Results, view := indexPeer(t, "sdk-v2", v2)
	newClient := publishedID(t, v2Results, ast.TypeFunction, "NewClient")
	closeID := publishedID(t, v2Results, ast.TypeMethod, "Close")

	const caller = "package sdk\n\nimport \"example.org/sdk/v2\"\n\nfunc Build() {\n\tsdkv2.NewClient()\n}\n\nfunc Use() {\n\tc := sdkv2.NewClient()\n\tc.Close()\n}\n"
	sdk := t.TempDir()
	writePeerTree(t, sdk, map[string]string{"go.mod": "module example.org/sdk\n", "sdk.go": caller})

	if got := peerCallsOf(t, "sdk", sdk, "sdk.go", peerFunction("sdk", "Build", "sdk.go"), servedBy(view)); !slices.Equal(got, []string{newClient}) {
		t.Fatalf("Build calls %v, want the peer's published [%s]", got, newClient)
	}
	got := peerCallsOf(t, "sdk", sdk, "sdk.go", peerFunction("sdk", "Use", "sdk.go"), servedBy(view))
	if !slices.Contains(got, newClient) || !slices.Contains(got, closeID) {
		t.Fatalf("Use calls %v, want %s and %s", got, newClient, closeID)
	}

	// A local v2/ package exists but declares neither symbol: the local result
	// stands and nothing links to the peer.
	writePeerTree(t, sdk, map[string]string{"v2/v2.go": "package sdkv2\n\ntype Client struct{}\n"})
	for _, fn := range []string{"Build", "Use"} {
		for _, c := range peerCallsOf(t, "sdk", sdk, "sdk.go", peerFunction("sdk", fn, "sdk.go"), servedBy(view)) {
			if c == newClient || c == closeID {
				t.Errorf("%s linked to the peer's %s although the caller has a local v2 package", fn, c)
			}
		}
	}
}

// TestCrossRepositoryCalls_PeerBindingBeforeLastSegment: a qualifier that
// binds, by declared package names, to exactly one import a peer serves
// resolves there, even when a local import's last path segment spells the
// same name. The legacy name map keyed `port` to the local import and linked
// the peer's call to the local package (review round 1 finding 3). A peer
// function the view does not admit gets a marker naming the bound import.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestCrossRepositoryCalls_PeerBindingBeforeLastSegment(t *testing.T) {
	engine := t.TempDir()
	writePeerTree(t, engine, map[string]string{
		"go.mod":   "module example.org/engine/v2\n",
		"port.go":  "package port\n\ntype Client struct{}\n\nfunc (c *Client) Close() {}\n\nfunc Run() {}\n",
		"other.go": "//go:build linux\n\npackage port\n\nfunc Other() {}\n",
	})
	results, view := indexPeer(t, "engine", engine)
	peerRun := publishedID(t, results, ast.TypeFunction, "Run")
	const otherMarker = "external:example.org/engine/v2.Other"

	app := t.TempDir()
	writePeerTree(t, app, map[string]string{
		"go.mod":            "module example.org/app\n",
		"port/port.go":      "package port\n\nfunc Run() {}\n\nfunc Other() {}\n",
		"util/port/port.go": "package localport\n\ntype Client struct{}\n\nfunc (c *Client) Close() {}\n\nfunc Run() {}\n",
		"blank/blank.go":    "package blank\n\nimport (\n\t_ \"example.org/app/port\"\n\t\"example.org/engine/v2\"\n)\n\nfunc F() {\n\tport.Run()\n\tport.Other()\n}\n",
		"dot/dot.go":        "package dot\n\nimport (\n\t. \"example.org/app/port\"\n\t\"example.org/engine/v2\"\n)\n\nvar _ = Other\n\nfunc F() {\n\tport.Run()\n\tport.Other()\n}\n",
		"named/named.go":    "package named\n\nimport (\n\t\"example.org/app/util/port\"\n\t\"example.org/engine/v2\"\n)\n\nfunc F() {\n\tport.Run()\n\tport.Other()\n}\n\nfunc G() {\n\tlocalport.Run()\n}\n\nfunc H(c *port.Client) {\n\tc.Close()\n}\n",
		"aliased/alias.go":  "package aliased\n\nimport (\n\tp \"example.org/app/port\"\n\t\"example.org/engine/v2\"\n)\n\nfunc F() {\n\tport.Run()\n\tport.Other()\n}\n\nfunc G() {\n\tp.Run()\n}\n",
	})
	served := servedBy(view)
	for _, rel := range []string{"blank/blank.go", "dot/dot.go", "named/named.go", "aliased/alias.go"} {
		got := peerCallsOf(t, "app", app, rel, peerFunction("app", "F", rel), served)
		if want := []string{peerRun, otherMarker}; !slices.Equal(got, want) {
			t.Errorf("%s: F calls %v, want %v", rel, got, want)
		}
	}
	// The local imports keep their own results: an alias resolves locally as
	// before, and a differently named local package never reaches the peer.
	localRun := peerFunction("app", "Run", "port/port.go")
	if got := peerCallsOf(t, "app", app, "aliased/alias.go", peerFunction("app", "G", "aliased/alias.go"), served); !slices.Equal(got, []string{localRun}) {
		t.Errorf("aliased: G calls %v, want the local [%s]", got, localRun)
	}
	if got := peerCallsOf(t, "app", app, "named/named.go", peerFunction("app", "G", "named/named.go"), served); slices.Contains(got, peerRun) {
		t.Errorf("named: localport.Run() linked to the peer: %v", got)
	}
	// The method path binds by declared names too: port.Client is the peer's.
	peerClose := publishedID(t, results, ast.TypeMethod, "Close")
	if got := peerCallsOf(t, "app", app, "named/named.go", peerFunction("app", "H", "named/named.go"), served); !slices.Equal(got, []string{peerClose}) {
		t.Errorf("named: H calls %v, want the peer's [%s]", got, peerClose)
	}
}

// parserMapEntries sums the entries of every map field of p: the parser's
// per-path state.
func parserMapEntries(p *Parser) int {
	n := 0
	v := reflect.ValueOf(p).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Map {
			n += f.Len()
		}
	}
	return n
}

// TestWatchParsesRetainNoDeclarations is review round 3's finding 4 probe:
// files created, parsed outside a walk (as a watch event parses them) and
// deleted leave no declarations behind. A watch parse carries none, and the
// parser's per-path state after 64 such files is no larger than after one.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestWatchParsesRetainNoDeclarations(t *testing.T) {
	churn := func(files int) int {
		root := t.TempDir()
		writePeerTree(t, root, map[string]string{"go.mod": "module example.org/churn\n"})
		p := NewParser(crossAuth, "churn", root)
		p.SetPeers(nil, "example.org/churn") // a watch parse gets the root claim too
		for i := range files {
			rel := filepath.Join("pkg", "f"+strconv.Itoa(i)+".go")
			writePeerTree(t, root, map[string]string{rel: "package pkg\n\ntype T" + strconv.Itoa(i) + " struct{}\n\nfunc F" + strconv.Itoa(i) + "() {}\n"})
			r, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
			if err != nil {
				t.Fatal(err)
			}
			if r.GoDecls != nil {
				t.Fatalf("a parse outside a walk carried declarations for %s", rel)
			}
			if err := os.Remove(filepath.Join(root, rel)); err != nil {
				t.Fatal(err)
			}
		}
		return parserMapEntries(p)
	}
	if one, many := churn(1), churn(64); many > one {
		t.Fatalf("the parser holds %d map entries after 64 churned files and %d after one: it retains per-file state", many, one)
	}

	// A walk parse does carry them, on its own result.
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{"go.mod": "module example.org/churn\n", "pkg/f.go": "package pkg\n\nfunc F() {}\n"})
	walker := NewParser(crossAuth, "churn", root)
	walker.SetPeers(nil, "example.org/churn")
	r, err := walker.ParseFile(ast.WithWalkScope(context.Background()), filepath.Join(root, "pkg/f.go"))
	if err != nil {
		t.Fatal(err)
	}
	if r.GoDecls == nil {
		t.Fatal("a walk parse carried no declarations")
	}
}

// TestModulePathSpellings: a go.mod's module path reads as the go command
// reads it, so equivalent spellings name one owner (review round 4 finding 2).
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestModulePathSpellings(t *testing.T) {
	for _, tc := range []struct{ gomod, want string }{
		{"module example.org/engine\n", "example.org/engine"},
		{"module (\n\texample.org/engine\n)\n", "example.org/engine"},
		{"module \"example.org/\\x65ngine\"\n", "example.org/engine"},
		{"// header\nmodule example.org/engine // trailing\n\ngo 1.26\n", "example.org/engine"},
		{"go 1.26\n", ""},
	} {
		if got := modulePathOf([]byte(tc.gomod)); got != tc.want {
			t.Errorf("modulePathOf(%q) = %q, want %q", tc.gomod, got, tc.want)
		}
	}
}
