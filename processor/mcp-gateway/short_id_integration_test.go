//go:build integration

package mcpgateway

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/component"
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	codecontext "github.com/c360studio/semsource/processor/code-context"
	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_ShortIDsOverTheRealGraph follows short IDs through the real ID
// listing, both real lenses and the real body store: an ID two repositories
// have, one that a single one has, one whose source is no longer configured, and
// one nothing has. HTTP keeps class, fragment and full handles.
// spec: mcp-gateway-contract / A short ID answers exactly one entity or is refused
// spec: mcp-gateway-contract / A read reply's IDs are short
// spec: mcp-gateway-contract / A read reply leaves out what it already says
// spec: mcp-gateway-contract / A read tool can be scoped to one repository
// spec: mcp-gateway-contract / A handle answers its one node with its body
func TestIntegration_ShortIDsOverTheRealGraph(t *testing.T) {
	tc, put := realGraphQuery(t)
	ctx := t.Context()
	platform := types.PlatformMeta{Org: "acme", Platform: "semsource"}
	store, err := objectstore.NewStoreWithConfig(ctx, tc.Client, objectstore.Config{
		BucketName: graph.BodyStoreBucket, InstanceName: graph.BodyStoreInstance})
	if err != nil {
		t.Fatalf("body store: %v", err)
	}
	// add writes an entity whose body names its repository, so an answer from the
	// wrong one shows.
	add := func(repo, tail string, facts map[string]any, storePredicate, keyPredicate string) string {
		id := "acme.semsource." + repo + "." + tail
		key := "body-" + strings.NewReplacer(".", "-", "_", "-").Replace(id)
		if err := store.Put(ctx, key, []byte("body of "+id)); err != nil {
			t.Fatalf("put body: %v", err)
		}
		facts[storePredicate], facts[keyPredicate] = graph.BodyStoreInstance, key
		facts["entity.ontology.class"] = "http://example.org/class"
		state := gtypes.EntityState{ID: id}
		for p, o := range facts {
			state.Triples = append(state.Triples, message.Triple{Subject: id, Predicate: p, Object: o, Source: "test", Timestamp: time.Now().UTC()})
		}
		put(state)
		return id
	}
	symbol := func(repo, path, name string) string {
		return add(repo, "golang.function."+ast.BuildInstanceID(path, name, ast.TypeFunction),
			map[string]any{ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: path, ast.CodeStartLine: 1, ast.CodeEndLine: 2},
			ast.CodeBodyStore, ast.CodeBodyKey)
	}
	passage := func(repo, path string, n int) string {
		return add(repo, "web.chunk."+entityid.EncodeInstance(entityid.PassageName(path, n)),
			map[string]any{source.DcTitle: "Guide § Install", source.DocType: "passage", source.DocFilePath: path, source.DocSection: "Install"},
			source.DocBodyStore, source.DocBodyKey)
	}
	file := func(repo, path string) string {
		name := path[strings.LastIndexByte(path, '/')+1:]
		return add(repo, "typescript.file."+ast.BuildInstanceID(path, name, ast.TypeFile),
			map[string]any{ast.DcTitle: name, ast.CodeType: "file", ast.CodePath: path}, ast.CodeBodyStore, ast.CodeBodyKey)
	}
	const a, b, gone = "github-com-acme-a", "github-com-acme-b", "github-com-acme-gone"
	symbol(a, "x/x.go", "New")
	newB := symbol(b, "x/x.go", "New")
	startA := symbol(a, "main.go", "Start")
	angular := file(a, "app/python/python.component.ts")
	angularShort := strings.Join(strings.Split(angular, ".")[3:], ".")
	oldGone := symbol(gone, "old.go", "Old")
	readmeA := passage(a, "README.md", 3)
	passage(b, "README.md", 3)
	guideB := passage(b, "docs/guide.md", 12)

	deps := component.Dependencies{NATSClient: tc.Client, Platform: platform, MetricsRegistry: metric.NewMetricsRegistry(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	// The name index answers the file-name queries; wait until it holds the name.
	startLifecycle(t, "graph-index", func() (component.Discoverable, error) {
		d := deps
		d.MetricsRegistry = metric.NewMetricsRegistry()
		return graphindex.CreateGraphIndex(json.RawMessage(`{}`), d)
	})
	indexed := func() bool {
		raw, err := tc.Client.RequestClassified(ctx, "graph.query.byName", []byte(`{"name":"python.component.ts"}`), 2*time.Second)
		return err == nil && strings.Contains(string(raw), angular)
	}
	for deadline := time.Now().Add(20 * time.Second); !indexed(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the name index never held python.component.ts")
		}
	}
	mux := http.NewServeMux()
	for lens, prefix := range map[string]string{"code": "code-context", "docs": "doc-context"} {
		cfg, _ := json.Marshal(map[string]any{"lens": lens, "source_systems": []string{a, b}})
		startLifecycle(t, prefix, func() (component.Discoverable, error) {
			d := deps
			d.MetricsRegistry = metric.NewMetricsRegistry()
			comp, err := codecontext.NewComponent(cfg, d)
			if err == nil {
				comp.(*codecontext.Component).RegisterHTTPHandlers("/"+prefix, mux)
			}
			return comp, err
		})
	}
	gateway, err := NewComponent(json.RawMessage(`{"namespace":"acme"}`), deps, nil)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	cs := connect(t, gateway.(*Component))

	for _, q := range []struct{ name, tool, query, repository, id, handle string }{
		{"one repository has the symbol", "code_context", "golang.function.main-go-Start", "", startA, "golang.function.main-go-Start"},
		{"the repository settles a shared symbol", "code_context", "golang.function.x-x-go-New", b, newB, "golang.function.x-x-go-New"},
		{"a source no longer configured", "code_context", "golang.function.old-go-Old", gone, oldGone, "golang.function.old-go-Old"},
		{"the same without naming it", "code_context", "golang.function.old-go-Old", "", oldGone, "golang.function.old-go-Old"},
		{"a file name that reads like an ID", "code_context", "python.component.ts", "", angular, angularShort},
		{"the same in its repository", "code_context", "python.component.ts", a, angular, angularShort},
		{"that file's short ID", "code_context", angularShort, "", angular, angularShort},
		{"a full ID", "code_context", startA, "", startA, "golang.function.main-go-Start"},
		{"one repository has the passage", "doc_context", "docs/guide.md#12", "", guideB, "docs/guide.md#12"},
		{"the repository settles a shared passage", "doc_context", "README.md#3", a, readmeA, "README.md#3"},
	} {
		t.Run(q.name, func(t *testing.T) {
			args := map[string]any{"query": q.query}
			if q.repository != "" {
				args["repository"] = q.repository
			}
			text := resultText(t, callTool(t, cs, q.tool, args))
			var reply struct {
				Nodes []map[string]any `json:"nodes"`
			}
			if err := json.Unmarshal([]byte(text), &reply); err != nil {
				t.Fatal(err)
			}
			if len(reply.Nodes) != 1 {
				t.Fatalf("%d nodes, want 1: %s", len(reply.Nodes), text)
			}
			n := reply.Nodes[0]
			if n["handle"] != q.handle || n["repository"] != strings.Split(q.id, ".")[2] || n["body"] != "body of "+q.id {
				t.Errorf("node = %v, want handle %q and the body of %s", n, q.handle, q.id)
			}
			if n["class"] != nil || n["fragment"] != nil {
				t.Errorf("node carries class or fragment: %v", n)
			}
		})
	}

	for _, q := range []struct {
		name, tool, query, repository string
		want                          []string
	}{
		{"a shared symbol", "code_context", "golang.function.x-x-go-New", "", []string{a, b, "Pass repository"}},
		{"a shared symbol's impact", "code_impact", "golang.function.x-x-go-New", "", []string{a, b, "Pass repository"}},
		{"a shared passage", "doc_context", "README.md#3", "", []string{a, b, "Pass repository"}},
		{"nothing has it", "code_context", "golang.function.main-go-Gone", "", []string{"no entity has the ID"}},
		{"another number", "doc_context", "docs/guide.md#1", "", []string{"no entity has the ID"}},
		{"not in that repository", "doc_context", "docs/guide.md#12", a, []string{"no entity has the ID", a}},
	} {
		t.Run(q.name, func(t *testing.T) {
			args := map[string]any{"query": q.query}
			if q.repository != "" {
				args["repository"] = q.repository
			}
			res := callTool(t, cs, q.tool, args)
			text := res.Content[0].(*mcp.TextContent).Text
			if !res.IsError {
				t.Fatalf("answered: %s", text)
			}
			for _, want := range q.want {
				if !strings.Contains(text, want) {
					t.Errorf("error %q does not say %q", text, want)
				}
			}
		})
	}

	t.Run("HTTP is unchanged", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/doc-context/context", bytes.NewBufferString(`{"query":"`+guideB+`"}`)))
		for _, want := range []string{`"handle":"` + guideB + `"`, `"class":"http://example.org/class"`, `"fragment":"install"`} {
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
				t.Errorf("HTTP %d reply lacks %s: %s", rec.Code, want, rec.Body.String())
			}
		}
	})
}
