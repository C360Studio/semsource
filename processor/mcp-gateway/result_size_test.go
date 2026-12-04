package mcpgateway

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeFusion answers every request with reply and records what was sent.
type fakeFusion struct {
	reply    string
	subjects []string
	requests []string
}

func (f *fakeFusion) request(_ context.Context, subject string, data []byte) ([]byte, error) {
	f.subjects = append(f.subjects, subject)
	f.requests = append(f.requests, string(data))
	return []byte(f.reply), nil
}

func connectFake(t *testing.T, reply string) (*mcp.ClientSession, *fakeFusion) {
	t.Helper()
	f := &fakeFusion{reply: reply}
	c := newTestComponent(nil)
	c.requestFn = f.request
	return connect(t, c), f
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %+v", res.Content)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("content = %T, want TextContent", res.Content[0])
	}
	return text.Text
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("decode got %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("decode want %q: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("JSON =\n%s\nwant\n%s", got, want)
	}
}

// searchReply carries bodies plus every truncation and failure signal a
// headings reply must keep.
const searchReply = `{"provenance":"lexical","truncated":true,"deferred":false,` +
	`"misses":[{"query":"x"}],"unhydrated":[{"handle":"a.b.c.web.passage.gone","reason":"not_found"}],` +
	`"nodes":[` +
	`{"name":"Flake policy","path":"AGENTS.md","fragment":"merge","handle":"a.b.c.web.passage.p-1","body":"A PR merges only when..."},` +
	`{"name":"Merge check","path":"docs/merge.md","handle":"a.b.c.web.passage.p-2","body_reason":"not_found"}]}`

// TestResultSizeHeadingsByDefault: doc_context without bodies asks for the
// body facet alone (no relations) and returns every node without its body,
// keeping truncated, misses, unhydrated and body_reason. Wrong behaviour it
// rules out: bodies passed through, or the reply rebuilt from a struct that
// drops a signal.
// spec: mcp-gateway-contract / A search caller chooses the result size
func TestResultSizeHeadingsByDefault(t *testing.T) {
	cs, f := connectFake(t, searchReply)
	text := resultText(t, callTool(t, cs, "doc_context", map[string]any{"query": "can a PR merge while a known flake issue is open"}))

	if len(f.requests) != 1 || f.subjects[0] != "docs.v1.context" {
		t.Fatalf("sent %v to %v, want one docs.v1.context request", f.requests, f.subjects)
	}
	sameJSON(t, f.requests[0], `{"query":"can a PR merge while a known flake issue is open","want":["body"]}`)
	sameJSON(t, text, `{"provenance":"lexical","truncated":true,"deferred":false,`+
		`"misses":[{"query":"x"}],"unhydrated":[{"handle":"a.b.c.web.passage.gone","reason":"not_found"}],`+
		`"nodes":[`+
		`{"name":"Flake policy","path":"AGENTS.md","fragment":"merge","handle":"a.b.c.web.passage.p-1","repository":"c"},`+
		`{"name":"Merge check","path":"docs/merge.md","handle":"a.b.c.web.passage.p-2","body_reason":"not_found","repository":"c"}]}`)
}

// TestResultSizeLimitAndBodies: limit becomes the node budget and bodies true
// sends today's request (no want), returning bodies as sent; with no limit
// no budget is sent, so the engine's default of 20 holds.
// spec: mcp-gateway-contract / A search caller chooses the result size
func TestResultSizeLimitAndBodies(t *testing.T) {
	cs, f := connectFake(t, searchReply)
	text := resultText(t, callTool(t, cs, "code_search", map[string]any{"query": "rule deadline timer re-arm", "limit": 3, "bodies": true}))
	if f.subjects[0] != "code.v1.search" {
		t.Fatalf("subject = %s, want code.v1.search", f.subjects[0])
	}
	sameJSON(t, f.requests[0], `{"query":"rule deadline timer re-arm","budget":{"max_nodes":3}}`)
	// Today's reply, with each handle's repository added (#529).
	sameJSON(t, text, `{"provenance":"lexical","truncated":true,"deferred":false,`+
		`"misses":[{"query":"x"}],"unhydrated":[{"handle":"a.b.c.web.passage.gone","reason":"not_found"}],`+
		`"nodes":[`+
		`{"name":"Flake policy","path":"AGENTS.md","fragment":"merge","handle":"a.b.c.web.passage.p-1","body":"A PR merges only when...","repository":"c"},`+
		`{"name":"Merge check","path":"docs/merge.md","handle":"a.b.c.web.passage.p-2","body_reason":"not_found","repository":"c"}]}`)

	_ = resultText(t, callTool(t, cs, "code_search", map[string]any{"query": "rule deadline timer re-arm"}))
	sameJSON(t, f.requests[1], `{"query":"rule deadline timer re-arm","want":["body"]}`)

	// A repository rides beside the sizing fields (#529).
	_ = resultText(t, callTool(t, cs, "doc_context", map[string]any{"query": "flake policy", "repository": "github-com-acme-svc", "limit": 5}))
	sameJSON(t, f.requests[2], `{"query":"flake policy","want":["body"],"budget":{"max_nodes":5},"repository":"github-com-acme-svc"}`)
}

// TestResultSizeLimitRange: 0 and 51 are refused before any request; 1 and 50
// are accepted.
// spec: mcp-gateway-contract / A search caller chooses the result size
func TestResultSizeLimitRange(t *testing.T) {
	cs, f := connectFake(t, `{"nodes":[]}`)
	for _, tool := range []string{"code_search", "doc_context"} {
		for _, limit := range []int{0, 51} {
			if res := callTool(t, cs, tool, map[string]any{"query": "q r", "limit": limit}); !res.IsError {
				t.Errorf("%s limit %d: want a tool error", tool, limit)
			}
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("out-of-range limits sent %v, want no request", f.requests)
	}
	for _, limit := range []int{1, 50} {
		_ = resultText(t, callTool(t, cs, "code_search", map[string]any{"query": "q r", "limit": limit}))
	}
	if len(f.requests) != 2 {
		t.Errorf("in-range limits sent %d requests, want 2", len(f.requests))
	}

	// The limit is read as an exact integer from the raw arguments: a token the
	// SDK's float-normalized copy would round to 50, a fraction, a string and
	// null are refused; an integral exponent form is accepted as its value.
	for _, raw := range []string{`50.0000000000000001`, `2.5`, `"3"`, `null`} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "code_search",
			Arguments: json.RawMessage(`{"query":"q r","limit":` + raw + `}`)})
		if err == nil && !res.IsError {
			t.Errorf("limit %s: want a refusal", raw)
		}
	}
	if len(f.requests) != 2 {
		t.Fatalf("refused limits sent %v, want no further request", f.requests[2:])
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "code_search",
		Arguments: json.RawMessage(`{"query":"q r","limit":1e1}`)})
	if err != nil {
		t.Fatal(err)
	}
	_ = resultText(t, res)
	sameJSON(t, f.requests[2], `{"query":"q r","want":["body"],"budget":{"max_nodes":10}}`)
}

// TestResultSizeToolSchema: both search tools advertise limit and bodies beside
// the required query.
// spec: mcp-gateway-contract / A search caller chooses the result size
func TestResultSizeToolSchema(t *testing.T) {
	cs := connect(t, newTestComponent(nil))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "code_search" && tool.Name != "doc_context" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"query", "limit", "bodies"} {
			if _, ok := schema.Properties[p]; !ok {
				t.Errorf("%s schema lacks %q: %s", tool.Name, p, raw)
			}
		}
		if !reflect.DeepEqual(schema.Required, []string{"query"}) {
			t.Errorf("%s required = %v, want [query]", tool.Name, schema.Required)
		}
	}
}

// TestDocHandleBody: a bare passage handle to doc_context sends today's request
// (bodies included) and returns the reply with its body, or its body_reason
// when the body did not load, plus the repository every handle gets.
// spec: mcp-gateway-contract / A handle answers its one node with its body
func TestDocHandleBody(t *testing.T) {
	const handle = "acme.semsource-1a2b3c.github-com-acme-svc.web.passage.readme-1"
	for _, field := range []string{`"body":"Passage one."`, `"body_reason":"not_found"`} {
		cs, f := connectFake(t, `{"provenance":"deterministic","nodes":[{"name":"Readme","handle":"`+handle+`",`+field+`}]}`)
		text := resultText(t, callTool(t, cs, "doc_context", map[string]any{"query": handle}))
		sameJSON(t, f.requests[0], `{"query":"`+handle+`"}`)
		sameJSON(t, text, `{"provenance":"deterministic","nodes":[{"name":"Readme","handle":"`+handle+`",`+field+`,"repository":"github-com-acme-svc"}]}`)
	}
}
