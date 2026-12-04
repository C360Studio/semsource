package mcpgateway

import (
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	gtypes "github.com/c360studio/semengine/graph"
)

// TestRepositoryField_NodesFromTwoRepositoriesAreToldApart: two nodes at the
// same relative path in two repositories each carry their own repository; a
// node without a handle gets none, and the rest of the reply is kept.
//
// spec: mcp-gateway-contract / A read-tool result names each identifiable node's repository
func TestRepositoryField_NodesFromTwoRepositoriesAreToldApart(t *testing.T) {
	raw := []byte(`{"provenance":"embedding","nodes":[` +
		`{"name":"GraphReader","path":"reader/reader.go","handle":"c360sem.semsource-9ada14.github-com-c360studio-semengine.golang.interface.reader-reader-go-GraphReader"},` +
		`{"name":"GraphReader","path":"reader/reader.go","handle":"c360sem.semsource-9ada14.github-com-c360studio-semsparql.golang.interface.reader-reader-go-GraphReader"},` +
		`{"name":"orphan"}` +
		`],"truncated":true,"contract_version":"1"}`)

	var got struct {
		Provenance      string `json:"provenance"`
		Truncated       bool   `json:"truncated"`
		ContractVersion string `json:"contract_version"`
		Nodes           []struct {
			Name       string  `json:"name"`
			Path       string  `json:"path"`
			Repository *string `json:"repository"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(withRepositories(raw), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Provenance != "embedding" || !got.Truncated || got.ContractVersion != "1" || len(got.Nodes) != 3 {
		t.Fatalf("reply lost fields: %+v", got)
	}
	want := []string{"github-com-c360studio-semengine", "github-com-c360studio-semsparql"}
	for i, w := range want {
		n := got.Nodes[i]
		if n.Repository == nil || *n.Repository != w || n.Path != "reader/reader.go" {
			t.Errorf("node %d = %+v, want repository %q and path reader/reader.go", i, n, w)
		}
	}
	if got.Nodes[2].Repository != nil {
		t.Errorf("a node without a handle carries repository %q", *got.Nodes[2].Repository)
	}
}

// TestRepositoryField_ReplyWithoutHandlesIsVerbatim: a reply with no node to
// name is passed on byte for byte.
//
// spec: mcp-gateway-contract / A read-tool result names each identifiable node's repository
func TestRepositoryField_ReplyWithoutHandlesIsVerbatim(t *testing.T) {
	for _, raw := range []string{
		`{"provenance":"deterministic","misses":[{"query":"Absent"}],"contract_version":"1"}`,
		`{"answer":"not a fusion reply"}`,
		`not json`,
	} {
		if got := string(withRepositories([]byte(raw))); got != raw {
			t.Errorf("withRepositories(%s) = %s, want it unchanged", raw, got)
		}
	}
}

// TestRepositoryField_GraphSearchMatchNamesItsRepository: a graph_search match,
// from the word list or the embedding list, carries its ID's system.
//
// spec: mcp-gateway-contract / A read-tool result names each identifiable node's repository
func TestRepositoryField_GraphSearchMatchNamesItsRepository(t *testing.T) {
	const id = "acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start"
	text := &gtypes.TextSearchData{Matched: 1, Matches: []gtypes.TextSearchMatch{{ID: id, Label: "Start", Score: 1}}}
	matches, _, _ := deriveMatches(text)
	if len(matches) != 1 || matches[0].Repository != "github-com-acme-svc" {
		t.Fatalf("word matches = %+v, want repository github-com-acme-svc", matches)
	}
	raw, err := json.Marshal(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil || wire["repository"] != "github-com-acme-svc" {
		t.Fatalf("match wire = %s, want \"repository\": \"github-com-acme-svc\"", raw)
	}

	semantic, err := json.Marshal(map[string]any{"results": []map[string]any{{"entity_id": id}}})
	if err != nil {
		t.Fatal(err)
	}
	vector, _, _, ok := deriveVectorMatches(semantic)
	if !ok || len(vector) != 1 || vector[0].Repository != "github-com-acme-svc" {
		t.Fatalf("vector matches = %+v (ok %v), want repository github-com-acme-svc", vector, ok)
	}
}

// TestRepositoryArgument_IsPassedThrough: the repository argument reaches the
// fusion request whenever it was sent, an explicit "" included (code-context
// refuses it as unknown); without one the request is byte-identical to before.
//
// spec: mcp-gateway-contract / A read tool can be scoped to one repository
func TestRepositoryArgument_IsPassedThrough(t *testing.T) {
	tests := []struct {
		arguments string
		want      string
	}{
		{`{"query":"Start","repository":"github-com-acme-engine"}`, `{"query":"Start","repository":"github-com-acme-engine"}`},
		{`{"query":"Start","repository":""}`, `{"query":"Start","repository":""}`},
		{`{"query":"Start"}`, `{"query":"Start"}`},
	}
	for _, tt := range tests {
		req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "code_context", Arguments: json.RawMessage(tt.arguments)}}
		got, err := fusionRequestBody("Start", repositoryArgument(req))
		if err != nil || string(got) != tt.want {
			t.Errorf("arguments %s: request = %s, %v; want %s", tt.arguments, got, err, tt.want)
		}
	}
}
