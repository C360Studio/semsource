package mcpgateway

import (
	"context"
	"encoding/json"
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

// TestCodeImpactDependentsRawNumbersAreExact sends each argument object as raw
// JSON through an MCP client session, so no float touches it before the tool:
// a valid page is forwarded exactly as sent, and an invalid one is a tool error
// with no request made.
// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
func TestCodeImpactDependentsRawNumbersAreExact(t *testing.T) {
	for _, tc := range []struct {
		args string
		page string // forwarded dependents; "" means refused before any request
	}{
		{`{"query":"A","offset":9007199254740993}`, `{"limit":25,"offset":9007199254740993}`},
		{`{"query":"A","offset":9223372036854775807}`, `{"limit":25,"offset":9223372036854775807}`},
		{`{"query":"A","offset":1e2,"limit":10.0}`, `{"limit":10,"offset":100}`},
		{`{"query":"A","limit":100}`, `{"limit":100,"offset":0}`},
		{`{"query":"A","limit":100.00000000000000001}`, ""},
		{`{"query":"A","offset":-1e-324}`, ""},
		{`{"query":"A","offset":9223372036854775808}`, ""},
		{`{"query":"A","limit":0}`, ""},
		{`{"query":"A","limit":101}`, ""},
		{`{"query":"A","limit":1.5}`, ""},
		{`{"query":"A","limit":null}`, ""},
		{`{"query":"A","offset":null}`, ""},
		{`{"query":"A","offset":-1}`, ""},
	} {
		c := newTestComponent(nil)
		var sent []string
		c.requestFn = func(_ context.Context, _ string, data []byte) ([]byte, error) {
			sent = append(sent, string(data))
			return []byte(`{"provenance":"deterministic","truncated":false,"contract_version":"2","dependents":{}}`), nil
		}
		res, err := connect(t, c).CallTool(context.Background(), &mcp.CallToolParams{
			Name: "code_impact", Arguments: json.RawMessage(tc.args)})
		if err != nil {
			t.Fatalf("%s: protocol error %v", tc.args, err)
		}
		if tc.page == "" {
			if !res.IsError || len(sent) != 0 {
				t.Fatalf("%s: isError=%v, %d requests; want a tool error and none", tc.args, res.IsError, len(sent))
			}
			continue
		}
		want := `{"query":"A","want":["body","impact"],"dependents":` + tc.page + `}`
		if res.IsError || len(sent) != 1 || sent[0] != want {
			t.Fatalf("%s: isError=%v, sent %v; want exactly %s", tc.args, res.IsError, sent, want)
		}
	}
}

// TestCodeImpactDependentsNoteSurvivesProjection: a Go interface seed's note
// and flag, a Go function seed's and a Go struct seed's (complete false, #711)
// reach the agent byte for byte
// through the repository projection, which rewrites a reply whose node has a
// handle.
// spec: fusion-gateway / Go interface dependents disclose what the index omits
// spec: fusion-gateway / Go function and method dependents disclose uses as a value
// spec: fusion-gateway / Go type dependents disclose that functions using the type are not indexed
// spec: fusion-gateway / Go function and method dependents disclose one-shot callers that could not be re-linked
func TestCodeImpactDependentsNoteSurvivesProjection(t *testing.T) {
	for _, tc := range []struct{ name, seed, page string }{
		{"Graphable", "acme.semsource-1a2b3c.github-com-acme-engine.golang.interface.Graphable",
			`{"entries":[],"total":0,"offset":0,"complete":false,"note":"This symbol's package was not type-checked and uses the hand resolver. Dependents can come from either provider; ` +
				`the limits below apply only to dependents in hand-resolved packages. An importer not re-checked since this symbol changed ` +
				`can still point to the wrong live target until it is edited or reindexed. In hand-resolved packages, this index can omit implementers ` +
				`declared in external test packages or build-constrained files, implementers outside the interface's own package and its importing packages, ` +
				`other interfaces with the same or a larger method set, and references in function signatures and bodies."}`},
		{"ManifestPayload", "acme.semsource-1a2b3c.github-com-acme-engine.golang.struct.ManifestPayload",
			`{"entries":[],"total":0,"offset":0,"complete":false,"note":"This symbol's package was not type-checked and uses the hand resolver. Dependents can come from either provider; ` +
				`the limits below apply only to dependents in hand-resolved packages. An importer not re-checked since this symbol changed ` +
				`can still point to the wrong live target until it is edited or reindexed. In hand-resolved packages, this index links a Go type from type ` +
				`declarations, package-level variable and constant types, and function signatures and receivers in the same ` +
				`module, so it can omit functions that build or convert it in their bodies, map, channel, function, generic ` +
				`and variadic types that use it, uses it cannot bind to one declaration across build variants or test ` +
				`packages, and references from another module."}`},
		{"CreateGraphIndexSpatial", "acme.semsource-1a2b3c.github-com-acme-engine.golang.function.CreateGraphIndexSpatial",
			`{"entries":[],"total":0,"offset":0,"complete":false,"note":"This symbol's package was not type-checked and uses the hand resolver. Dependents can come from either provider; ` +
				`the limits below apply only to dependents in hand-resolved packages. An importer not re-checked since this symbol changed ` +
				`can still point to the wrong live target until it is edited or reindexed. In hand-resolved packages, this index links only calls made inside function ` +
				`and method bodies, so it can omit uses as a value (a struct field, an argument, a map or slice entry) and ` +
				`calls in package-level variable initializers. Go callers in another module, including a module in the same ` +
				`repository, may be missing when the caller is in a Go workspace or its module has a replacement covering ` +
				`the import. Cross-repository callers may also be missing when the caller's local package could not be inspected. ` +
				`A caller indexed once may be missing if its walk began before the target repository’s declarations were ` +
				`available and its original checkout could not be verified for re-linking."}`},
	} {
		c := newTestComponent(nil)
		c.requestFn = func(context.Context, string, []byte) ([]byte, error) {
			return []byte(`{"provenance":"deterministic","nodes":[{"name":"` + tc.name + `","handle":"` + tc.seed + `"}],` +
				`"truncated":false,"contract_version":"2","dependents":{"` + tc.seed + `":` + tc.page + `}}`), nil
		}
		res := callTool(t, connect(t, c), "code_impact", map[string]any{"query": tc.name})
		text := res.Content[0].(*mcp.TextContent).Text
		if res.IsError || !strings.Contains(text, `"repository":"github-com-acme-engine"`) || !strings.Contains(text, tc.page) {
			t.Fatalf("%s: projected reply lost the node repository or the dependents note: %s", tc.name, text)
		}
	}
}
