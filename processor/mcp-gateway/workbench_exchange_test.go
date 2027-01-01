package mcpgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
)

// workbenchExchanges is the raw HTTP the workbench's browser tests replay.
const workbenchExchanges = "ui/src/tests/fixtures/mcp-exchanges.json"

// exchange is one raw HTTP answer of the MCP endpoint.
type exchange struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Session     bool   `json:"session"`
	Body        string `json:"body"`
}

// workbenchReplies are backend replies, one per read tool, with the fields the
// workbench must not lose: short IDs, markup in a body, a missing body, paging,
// incompleteness, and bodies left out of a comparison that lists every change.
var workbenchReplies = map[string]string{
	"code.v1.context": `{"contract_version":"2","provenance":"deterministic","nodes":[{"name":"Start","kind":"function",` +
		`"path":"main.go","lines":[10,12],"body":"func Start() {\n\t// <script>window.pwned = true</script>\n}",` +
		`"relations":{"caller":[{"name":"main","path":"main.go","line":4}]},"class":"func",` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start"}],"truncated":false}`,
	"code.v1.search": `{"contract_version":"2","provenance":"lexical","nodes":[{"name":"Start","kind":"function","path":"main.go",` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start"},{"name":"Stop","kind":"function",` +
		`"path":"main.go","body_reason":"not_found",` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Stop"}],` +
		`"bodies_not_indexed":3,"truncated":true}`,
	"docs.v1.context": `{"contract_version":"2","provenance":"lexical","nodes":[{"name":"Guide > Setup","kind":"passage",` +
		`"path":"docs/guide.md","fragment":"setup","body_reason":"error",` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-svc.web.chunk.docs_2fguide_2emd_230012"}],"truncated":false}`,
	"code.v1.impact": `{"contract_version":"2","provenance":"deterministic","nodes":[{"name":"Start","kind":"function",` +
		`"path":"main.go","handle":"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start"}],` +
		`"impact":{"nodes":16,"files":4,"truncated":false},"dependents":{` +
		`"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start":{"entries":[{"role":"caller","name":"main",` +
		`"kind":"function","path":"main.go","line":4,` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-main",` +
		`"repository":"github-com-acme-svc","test":false}],"total":16,"offset":0,"next_offset":1,"complete":false,` +
		`"note":"Calls through an interface are not listed."}},"truncated":false}`,
	"graph.query.versionDiff": `{"project":"svc","from":"1.0.0","to":"1.1.0","ready":true,"counts":{"added":0,"removed":0,` +
		`"changed":2,"unchanged":9007199254740993,"indeterminate":0},"changes":[{"name":"Start","path":"main.go","type":"function",` +
		`"status":"changed","from_id":"acme.semsource-1a2b3c.svc-1-0-0.golang.function.main-go-Start",` +
		`"to_id":"acme.semsource-1a2b3c.svc-1-1-0.golang.function.main-go-Start","from_body":"func Start() {}"},` +
		`{"name":"Stop","path":"main.go","type":"function","status":"changed","to_body_error":true}],` +
		`"omitted_bodies":2,"failed_bodies":1}`,
}

// exchangeRecorder sends raw HTTP to an MCP endpoint and keeps the answers.
type exchangeRecorder struct {
	t    *testing.T
	url  string
	seen map[string]exchange
}

// send keeps the answer under name and returns its session ID, if any.
func (r exchangeRecorder) send(name, method, session, body string) string {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, r.url, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	id := resp.Header.Get("Mcp-Session-Id")
	r.seen[name] = exchange{resp.StatusCode, resp.Header.Get("Content-Type"), id != "", string(raw)}
	return id
}

// call runs one tool in a session.
func (r exchangeRecorder) call(name, session, tool, arguments string) {
	r.t.Helper()
	r.send(name, http.MethodPost, session, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"`+tool+
		`","arguments":`+arguments+`,"_meta":{"`+fullIDsKey+`":true}}}`)
}

// recordWorkbenchExchanges holds the conversations the workbench's client has
// with a gateway whose backend answers workbenchReplies.
func recordWorkbenchExchanges(t *testing.T) map[string]exchange {
	t.Helper()
	recorded, err := os.ReadFile("testdata/searchgraph-alpha6-tier0.reply.json")
	if err != nil {
		t.Fatal(err)
	}
	c := newTestComponent(nil)
	c.authority = entityid.Authority{Org: "acme", Platform: "semsource-1a2b3c"}
	c.requestFn = func(_ context.Context, subject string, _ []byte) ([]byte, error) {
		if subject == "graph.query.searchGraph" {
			return recorded, nil
		}
		if reply, ok := workbenchReplies[subject]; ok {
			return []byte(reply), nil
		}
		return nil, fmt.Errorf("unexpected request to %s", subject)
	}
	mux := http.NewServeMux()
	c.RegisterHTTPHandlers("/mcp-gateway/", mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	r := exchangeRecorder{t, srv.URL + "/mcp-gateway/mcp", map[string]exchange{}}
	r.call("call_without_session", "", "code_search", `{"query":"start"}`)
	id := r.send("initialize", http.MethodPost, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":`+
		`{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"semsource-workbench","version":"1"}}}`)
	r.send("initialized", http.MethodPost, id, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	r.send("tools_list", http.MethodPost, id, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	r.call("code_context", id, "code_context", `{"query":"Start"}`)
	r.call("code_search", id, "code_search", `{"query":"start"}`)
	r.call("doc_context", id, "doc_context", `{"query":"setup"}`)
	r.call("code_impact", id, "code_impact", `{"query":"Start","limit":1}`)
	r.call("graph_search", id, "graph_search", `{"query":"sensor driver config"}`)
	r.call("code_changes", id, "code_changes", `{"project":"svc","from":"1.0.0","to":"1.1.0"}`)
	r.call("refused_argument", id, "code_search", `{"query":"start","limit":51}`)
	r.send("delete", http.MethodDelete, id, "")
	r.call("call_after_delete", id, "code_search", `{"query":"start"}`)
	return r.seen
}

// TestWorkbenchExchangesMatchTheEndpoint: the HTTP the workbench's tests replay
// is what this endpoint answers now, so its client cannot be tested against a
// protocol, a tool list or a reply shape the server no longer has. Run with
// UPDATE_WORKBENCH_EXCHANGES=1 after a deliberate change.
//
// spec: source-workbench / The search panel runs the agent read tools
func TestWorkbenchExchangesMatchTheEndpoint(t *testing.T) {
	got := recordWorkbenchExchanges(t)
	path := filepath.Join("..", "..", filepath.FromSlash(workbenchExchanges))
	if os.Getenv("UPDATE_WORKBENCH_EXCHANGES") != "" {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]exchange
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for name, e := range got {
		if want[name] != e {
			t.Errorf("%s: the endpoint answers\n%+v\nbut %s has\n%+v\nrerun with UPDATE_WORKBENCH_EXCHANGES=1 if this is deliberate",
				name, e, workbenchExchanges, want[name])
		}
	}
	if len(want) != len(got) {
		t.Errorf("%s has %d exchanges, want %d", workbenchExchanges, len(want), len(got))
	}
}
