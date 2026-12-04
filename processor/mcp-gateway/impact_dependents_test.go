package mcpgateway

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
// spec: fusion-gateway / Impact names its dependents
// spec: mcp-gateway-contract / A read tool can be scoped to one repository
func TestCodeImpactDependentsRequestsAPageWithoutRelations(t *testing.T) {
	const reply = `{"provenance":"deterministic","nodes":[{"name":"NewDecoder","handle":"h"}],` +
		`"truncated":false,"contract_version":"1","dependents":{"h":{"entries":[],"total":16,"offset":5,"complete":true}}}`
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"default page", map[string]any{"query": "NewDecoder"},
			`{"query":"NewDecoder","want":["body","impact"],"dependents":{"limit":25,"offset":0}}`},
		{"limit 5", map[string]any{"query": "NewDecoder", "limit": 5},
			`{"query":"NewDecoder","want":["body","impact"],"dependents":{"limit":5,"offset":0}}`},
		{"the rest", map[string]any{"query": "NewDecoder", "offset": 5, "limit": 100},
			`{"query":"NewDecoder","want":["body","impact"],"dependents":{"limit":100,"offset":5}}`},
		{"scoped to a repository", map[string]any{"query": "NewDecoder", "repository": "github-com-acme-engine"},
			`{"query":"NewDecoder","repository":"github-com-acme-engine","want":["body","impact"],"dependents":{"limit":25,"offset":0}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestComponent(nil)
			var subject, sent string
			c.requestFn = func(_ context.Context, s string, data []byte) ([]byte, error) {
				subject, sent = s, string(data)
				return []byte(reply), nil
			}
			res := callTool(t, connect(t, c), "code_impact", tc.args)
			if res.IsError {
				t.Fatalf("tool error: %+v", res.Content)
			}
			if subject != "code.v1.impact" || sent != tc.want {
				t.Fatalf("sent %s %s, want code.v1.impact %s", subject, sent, tc.want)
			}
			if got := res.Content[0].(*mcp.TextContent).Text; got != reply {
				t.Fatalf("reply not passed through verbatim: %s", got)
			}
		})
	}
}

// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
func TestCodeImpactDependentsPageOutOfRangeIsAToolError(t *testing.T) {
	for _, args := range []map[string]any{
		{"query": "NewDecoder", "limit": 0},
		{"query": "NewDecoder", "limit": 101},
		{"query": "NewDecoder", "offset": -1},
		{"query": "NewDecoder", "limit": nil},
		{"query": "NewDecoder", "offset": nil},
	} {
		c := newTestComponent(nil)
		called := false
		c.requestFn = func(context.Context, string, []byte) ([]byte, error) {
			called = true
			return nil, nil
		}
		if res := callTool(t, connect(t, c), "code_impact", args); !res.IsError || called {
			t.Fatalf("%v: isError=%v requested=%v, want a tool error before any request", args, res.IsError, called)
		}
	}
}

// TestCodeImpactDependentsSparseEntryKeepsEveryKey: the repository projection
// rewrites a reply whose node has a handle; a dependent with no kind, path or
// line still carries all eight keys through it.
// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
func TestCodeImpactDependentsSparseEntryKeepsEveryKey(t *testing.T) {
	const (
		seed  = "acme.semsource-1a2b3c.github-com-acme-engine.golang.function.Dispatch"
		entry = `{"role":"caller","name":"OnEvent","kind":"","path":"","line":0,` +
			`"handle":"acme.semsource-1a2b3c.github-com-acme-engine.golang.function.OnEvent",` +
			`"repository":"github-com-acme-engine","test":false}`
	)
	c := newTestComponent(nil)
	c.requestFn = func(context.Context, string, []byte) ([]byte, error) {
		return []byte(`{"provenance":"deterministic","nodes":[{"name":"Dispatch","handle":"` + seed + `"}],` +
			`"truncated":false,"contract_version":"2","dependents":{"` + seed + `":{"entries":[` + entry +
			`],"total":1,"offset":0,"complete":true}}}`), nil
	}
	res := callTool(t, connect(t, c), "code_impact", map[string]any{"query": "Dispatch"})
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError || !strings.Contains(text, `"repository":"github-com-acme-engine"`) || !strings.Contains(text, entry) {
		t.Fatalf("projected reply lost the node repository or a sparse entry key: %s", text)
	}
}
