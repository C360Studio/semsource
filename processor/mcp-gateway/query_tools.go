package mcpgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/fusion/lens/docs"
)

// QueryInput is the shared argument for the fused query tools. The per-tool
// Description tells the agent what kind of query to pass (symbol name vs. natural
// language); the field itself is a free-form query string.
type QueryInput struct {
	Query string `json:"query" jsonschema:"the query — a symbol name (e.g. registerProvidedStores) for context/impact, or a natural-language phrase for search"`
	// Repository limits where the question starts (#529, D2); results still
	// name dependents in every repository. The field advertises the argument
	// in the tool schema; the value is forwarded from the raw arguments by
	// repositoryArgument, which keeps an explicit "" apart from an omission.
	Repository string `json:"repository,omitempty" jsonschema:"optional: start only from this repository (a result's repository value)"`
}

// maxSearchLimit is the largest result count a code_search or doc_context
// caller may ask for (D4); the default is the engine's Budget.MaxNodes, 20.
const maxSearchLimit = 50

// SearchInput is the code_search and doc_context argument set: the query plus
// the caller's choice of result size (D4).
type SearchInput struct {
	QueryInput
	Limit  *int `json:"limit,omitempty" jsonschema:"1-50, default 20"`
	Bodies bool `json:"bodies,omitempty" jsonschema:"include bodies"`
}

// GraphSearchInput is the graph_search argument: a natural-language question
// about the corpus as a whole, not a symbol name.
type GraphSearchInput struct {
	Query string `json:"query" jsonschema:"a natural-language question about the indexed corpus as a whole (e.g. 'how does readiness gating work'), not a symbol name"`
}

// ChangesInput is the argument for the code_changes tool: a project (source
// identity) and two version identifiers to compare.
type ChangesInput struct {
	Project string `json:"project" jsonschema:"the project / source identity (code.artifact.project, e.g. a module path or repo slug)"`
	From    string `json:"from" jsonschema:"the older version to compare from (code.artifact.version, e.g. 1.9.0)"`
	To      string `json:"to" jsonschema:"the newer version to compare to (code.artifact.version, e.g. 1.10.0)"`
}

// codeChanges returns the symbol-level changeset between two versions of a
// project: added / removed / changed / unchanged (counted) symbols, with verbatim
// before/after bodies for changed ones. Forwards to graph.query.versionDiff.
func (c *Component) codeChanges(ctx context.Context, _ *mcp.CallToolRequest, in ChangesInput) (*mcp.CallToolResult, any, error) {
	if in.Project == "" || in.From == "" || in.To == "" {
		return nil, nil, fmt.Errorf("project, from, and to are required")
	}
	data, err := json.Marshal(map[string]string{"project": in.Project, "from": in.From, "to": in.To})
	if err != nil {
		return nil, nil, fmt.Errorf("marshal request: %w", err)
	}
	resp, err := c.request(ctx, "graph.query.versionDiff", data)
	if err != nil {
		return nil, nil, fmt.Errorf("version diff failed: %w", err)
	}
	return textResult(resp), nil, nil
}

// codeContext returns the fused code answer: the resolved symbol, its verbatim
// body, and its callers/callees — the primary "show me this code and how it
// connects" query.
func (c *Component) codeContext(ctx context.Context, req *mcp.CallToolRequest, in QueryInput) (*mcp.CallToolResult, any, error) {
	return c.fusionQuery(ctx, "code.v1.context", in.Query, repositoryArgument(req))
}

// codeImpact returns the reverse-dependency closure of a symbol: what depends on
// it, i.e. what would break if you change it. The query grep cannot answer.
func (c *Component) codeImpact(ctx context.Context, req *mcp.CallToolRequest, in QueryInput) (*mcp.CallToolResult, any, error) {
	return c.fusionQuery(ctx, "code.v1.impact", in.Query, repositoryArgument(req))
}

// codeSearch does semantic/natural-language discovery over the indexed code —
// "where is the retry-with-backoff logic" — returning matching symbol headings,
// or bodies when asked (D4).
func (c *Component) codeSearch(ctx context.Context, req *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
	return c.searchQuery(ctx, "code.v1.search", in, repositoryArgument(req), false)
}

// docContext returns fused documentation context (READMEs/ADRs/prose) for a
// query — the intended design, not just the code. A passage handle as the query
// returns that passage with its body (D5); anything else returns headings unless
// bodies are asked for (D4).
func (c *Component) docContext(ctx context.Context, req *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
	return c.searchQuery(ctx, "docs.v1.context", in, repositoryArgument(req), docs.IsHandle(in.Query))
}

// searchQuery sends a sized search. With bodies (asked for, or a followed
// handle) it is today's request plus the limit; for headings it asks for the
// body facet alone, so no relations are read to be discarded, and leaves each
// node's body out of the reply. The server still hydrates the bodies: no
// supported request asks the engine for nodes without one.
func (c *Component) searchQuery(ctx context.Context, subject string, in SearchInput, repository *string, handle bool) (*mcp.CallToolResult, any, error) {
	if in.Query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	req := fusion.Request{Query: in.Query}
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > maxSearchLimit {
			return nil, nil, fmt.Errorf("limit must be between 1 and %d, got %d", maxSearchLimit, *in.Limit)
		}
		req.Budget.MaxNodes = *in.Limit
	}
	headings := !in.Bodies && !handle
	if headings {
		req.Want = []fusion.Want{fusion.WantBody}
	}
	// The repository rides beside the fusion.Request fields, sent whenever the
	// caller sent one (see fusionRequestBody).
	data, err := json.Marshal(struct {
		fusion.Request
		Repository *string `json:"repository,omitempty"`
	}{req, repository})
	if err != nil {
		return nil, nil, fmt.Errorf("marshal query: %w", err)
	}
	resp, err := c.fusionRequest(ctx, subject, data)
	if err != nil {
		return nil, nil, err
	}
	if headings {
		resp = withoutBodies(resp)
	}
	return textResult(withRepositories(resp)), nil, nil
}

// withoutBodies removes "body" from every node of a fusion reply and keeps
// every other field, so truncation and failure signals (truncated, body_reason,
// misses, unhydrated, deferred) reach the caller unchanged. Fields are kept as
// raw JSON, so a field this gateway does not know survives too. A reply that is
// not a JSON object with a node list is returned as it came.
func withoutBodies(raw []byte) []byte {
	var reply map[string]json.RawMessage
	if json.Unmarshal(raw, &reply) != nil || reply["nodes"] == nil {
		return raw
	}
	var nodes []map[string]json.RawMessage
	if json.Unmarshal(reply["nodes"], &nodes) != nil {
		return raw
	}
	for _, n := range nodes {
		delete(n, "body")
	}
	var err error
	if reply["nodes"], err = json.Marshal(nodes); err != nil {
		return raw
	}
	out, err := json.Marshal(reply)
	if err != nil {
		return raw
	}
	return out
}

// graphSearch answers a corpus-wide thematic question. It routes to
// graph.query.searchGraph, which the pinned substrate answers as globalSearch:
// a word search over every entity, grouped by community afterwards. At tier 0
// it is words only, so a question whose words match nothing answers empty; at
// tier 1 it merges the word and embedding lists (see buildGraphSearchResult).
//
// The result is a RANKED, BOUNDED match list plus a disclosure of the rung the
// answer reached. It is deliberately not the substrate payload verbatim: on a
// live 119-entity corpus a 38-hit query returned 197 KB of entity triples whose
// only "content" was a body-by-reference key — 11x the cost of code_search for
// an answer an agent cannot read. A search verb's job is to rank so the agent
// can follow up on the IDs worth reading.
//
// The request is the substrate's GlobalSearchRequest, decoded strictly: only
// the query and the match limit are sent. The limit is the result cap, so the
// substrate ranks and bounds the reply itself and reports the true total in
// matched.
func (c *Component) graphSearch(ctx context.Context, _ *mcp.CallToolRequest, in GraphSearchInput) (*mcp.CallToolResult, any, error) {
	if in.Query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	data, err := json.Marshal(gtypes.GlobalSearchRequest{Query: in.Query, Limit: maxGraphMatches})
	if err != nil {
		return nil, nil, fmt.Errorf("marshal query: %w", err)
	}
	resp, err := c.request(ctx, "graph.query.searchGraph", data)
	if err != nil {
		return nil, nil, fmt.Errorf("graph search failed: %w", err)
	}

	result := graphSearchResult{Retrieval: unknownDisclosure()}
	var reply graphSearchReply
	if err := json.Unmarshal(resp, &reply); err == nil {
		result = buildGraphSearchResult(&reply.Data)
	}
	// An unreadable payload reports the unknown rung rather than failing the
	// call, and says nothing about matches we cannot see.
	out, err := json.Marshal(result)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal graph search result: %w", err)
	}
	return textResult(out), nil, nil
}

// fusionQuery sends a fusion.Request ({"query": ...}, plus the caller's
// repository) to a code-context / doc-context verb subject and returns the
// fusion.Response JSON with each identifiable node's repository added. Each
// verb applies its own default facet set server-side when Want is omitted. An
// unknown repository, an explicit "" included, comes back as a permanent
// invalid_request refusal naming the configured source systems.
func (c *Component) fusionQuery(ctx context.Context, subject, query string, repository *string) (*mcp.CallToolResult, any, error) {
	if query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	data, err := fusionRequestBody(query, repository)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal query: %w", err)
	}
	resp, err := c.fusionRequest(ctx, subject, data)
	if err != nil {
		return nil, nil, err
	}
	return textResult(withRepositories(resp)), nil, nil
}

// fusionRequest sends one encoded fusion request and returns the reply bytes.
func (c *Component) fusionRequest(ctx context.Context, subject string, data []byte) ([]byte, error) {
	resp, err := c.request(ctx, subject, data)
	if err != nil {
		// Name a handler's error code, as the source tools do, so an agent can
		// tell a permanent refusal (not_enabled) from an outage it may retry.
		var ce *errs.ClassifiedError
		if errors.As(err, &ce) && ce.Code != "" {
			return nil, fmt.Errorf("fusion query failed: %s: %w", ce.Code, err)
		}
		return nil, fmt.Errorf("fusion query failed: %w", err)
	}
	return resp, nil
}
