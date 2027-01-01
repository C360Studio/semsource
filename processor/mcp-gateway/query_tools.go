package mcpgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/internal/exactint"
	"github.com/c360studio/semsource/source/fusion/lens/docs"
)

// QueryInput is the shared argument for the fused query tools. The per-tool
// Description tells the agent what kind of query to pass (symbol name vs. natural
// language); the field itself is a free-form query string.
type QueryInput struct {
	Query string `json:"query" jsonschema:"a symbol name (e.g. registerProvidedStores), a returned handle, or a natural-language phrase for search"`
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
// the caller's choice of result size (D4). Limit advertises the argument; the
// handler reads its value from the raw arguments (searchLimit), because the SDK
// decodes a float-normalized copy, as for code_impact's page.
type SearchInput struct {
	QueryInput
	Limit *int `json:"limit,omitempty" jsonschema:"1-50, default 20"`
	// Bodies is tri-state: omitted takes the query's default (headings, or the
	// body for a bare passage handle); an explicit value wins (D4, D5).
	Bodies *bool `json:"bodies,omitempty" jsonschema:"include bodies"`
}

// ImpactInput is the code_impact argument: a symbol name and a page of each
// resolved symbol's direct dependents. It is the tool's advertised schema
// (impactInputSchema); the handler decodes impactCall instead and reads offset
// and limit from the raw arguments, because the SDK decodes a float-normalized
// copy (100.00000000000000001 reads as 100, 2^53+1 rounds, max int64 overflows).
type ImpactInput struct {
	Query string `json:"query" jsonschema:"a symbol name, e.g. NewDecoder, or a returned handle"`
	// Repository is forwarded from the raw arguments, as QueryInput's is.
	Repository string `json:"repository,omitempty" jsonschema:"optional: start only from this repository (a result's repository value)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"dependents to skip (default 0)"`
	Limit      *int   `json:"limit,omitempty" jsonschema:"dependents per page, 1-100 (default 25)"`
}

// impactCall is what the code_impact handler decodes from the SDK's copy of the
// arguments: the strings only.
type impactCall struct {
	Query string `json:"query"`
}

// impactInputSchema is ImpactInput's schema, given to the SDK explicitly so the
// advertised schema stays ImpactInput's while the handler decodes impactCall.
func impactInputSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[ImpactInput](nil)
	if err != nil {
		// ImpactInput is a fixed struct of strings and ints; inference cannot fail.
		panic(fmt.Sprintf("code_impact input schema: %v", err))
	}
	return schema
}

// GraphSearchInput is the graph_search argument, exactly one of the two: a
// natural-language question about the corpus as a whole, not a symbol name, or
// a project whose declared dependencies to list (#958).
type GraphSearchInput struct {
	Query          string `json:"query,omitempty" jsonschema:"a natural-language question about the indexed corpus as a whole (e.g. 'how does readiness gating work'), not a symbol name"`
	DependenciesOf string `json:"dependencies_of,omitempty" jsonschema:"instead of query: a project's name, its manifest's path in the repository, or its full ID"`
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
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	query, repository, err := c.followShortID(ctx, in.Query, repositoryArgument(req), codeTail)
	if err != nil {
		return nil, nil, err
	}
	return c.fusionQuery(ctx, req, "code.v1.context", query, repository)
}

// codeImpact returns the reverse-dependency closure of a symbol: what depends on
// it, i.e. what would break if you change it. The query grep cannot answer. It
// always asks for a page of each seed's direct dependents and leaves relations
// out, so its nodes do not carry the engine's 12-per-role refs (D3), nor the
// body, which code_context returns (#935).
func (c *Component) codeImpact(ctx context.Context, req *mcp.CallToolRequest, in impactCall) (*mcp.CallToolResult, any, error) {
	offset, limit, ok := pageArguments(req)
	if !ok {
		return nil, nil, fmt.Errorf("offset must be an integer >= 0 and limit an integer 1-100")
	}
	if in.Query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	query, repository, err := c.followShortID(ctx, in.Query, repositoryArgument(req), codeTail)
	if err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(struct {
		Query      string           `json:"query"`
		Repository *string          `json:"repository,omitempty"`
		Want       []string         `json:"want"`
		Dependents map[string]int64 `json:"dependents"`
	}{query, repository, []string{"impact"}, map[string]int64{"offset": offset, "limit": limit}})
	if err != nil {
		return nil, nil, fmt.Errorf("marshal query: %w", err)
	}
	return c.fusionSend(ctx, req, "code.v1.impact", data)
}

// codeSearch does semantic/natural-language discovery over the indexed code —
// "where is the retry-with-backoff logic" — returning matching symbol headings,
// or bodies when asked (D4).
func (c *Component) codeSearch(ctx context.Context, req *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
	return c.searchQuery(ctx, "code.v1.search", in, repositoryArgument(req), req, false)
}

// docContext returns fused documentation context (READMEs/ADRs/prose) for a
// query — the intended design, not just the code. A passage handle as the query
// returns that passage with its body (D5); anything else returns headings unless
// bodies are asked for (D4).
func (c *Component) docContext(ctx context.Context, req *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	query, repository, err := c.followShortID(ctx, in.Query, repositoryArgument(req), passageTail)
	if err != nil {
		return nil, nil, err
	}
	in.Query = query
	return c.searchQuery(ctx, "docs.v1.context", in, repository, req, docs.IsHandle(query))
}

// searchQuery sends a sized search. With bodies (asked for, or a followed
// handle when bodies is omitted) it is today's request plus the limit; for headings it asks for the
// body facet alone, so no relations are read to be discarded, and leaves each
// node's body out of the reply. The server still hydrates the bodies: no
// supported request asks the engine for nodes without one.
func (c *Component) searchQuery(ctx context.Context, subject string, in SearchInput, repository *string, call *mcp.CallToolRequest, handle bool) (*mcp.CallToolResult, any, error) {
	limit, ok := searchLimit(call)
	if !ok {
		return nil, nil, fmt.Errorf("limit must be an integer between 1 and %d", maxSearchLimit)
	}
	if in.Query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	req := fusion.Request{Query: in.Query, Budget: fusion.Budget{MaxNodes: int(limit)}}
	headings := !handle
	if in.Bodies != nil {
		headings = !*in.Bodies
	}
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
	return c.fusionResult(call, resp, subject == "docs.v1.context"), nil, nil
}

// searchLimit reads a search's limit from the raw arguments as an exact
// integer: 0 (the engine's default of 20) when omitted, and false for a null, a
// non-integer or a value outside 1-maxSearchLimit.
func searchLimit(req *mcp.CallToolRequest) (int64, bool) {
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return 0, true
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(req.Params.Arguments, &args) != nil {
		return 0, false
	}
	raw, sent := args["limit"]
	if !sent {
		return 0, true
	}
	limit, ok := exactint.Parse(raw)
	if !ok || limit < 1 || limit > maxSearchLimit {
		return 0, false
	}
	return limit, true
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
// the query and the match limit are sent. The limit is the substrate's
// maximum, not the 25 rows shown: the substrate ranks, bounds and fits the
// reply itself and reports the true total in matched, and fillByType picks
// the rows from the fetched list so one entity type cannot fill them all
// (#809). The answer text and community groups count the fetched list.
//
// The substrate reads every fetched match's entity in one batch before it
// fits the reply, so 100 large entities (a multi-module release history) can
// be refused as response_too_large where 25 fit. That refusal alone is retried
// once at 25, the limit before #809; a second failure is returned as it came.
//
// A question about versions or dependencies then gets the dependencies it names
// (addDependencyRows), read in what is left of one request timeout.
//
// With dependencies_of nothing is searched: see dependenciesOf.
func (c *Component) graphSearch(ctx context.Context, _ *mcp.CallToolRequest, in GraphSearchInput) (*mcp.CallToolResult, any, error) {
	asksProject := strings.TrimSpace(in.DependenciesOf) != ""
	if asksProject == (strings.TrimSpace(in.Query) != "") {
		return nil, nil, fmt.Errorf("send exactly one of query and dependencies_of")
	}
	if asksProject {
		listed, err := c.dependenciesOf(ctx, in.DependenciesOf)
		if err != nil {
			return nil, nil, fmt.Errorf("dependencies_of failed: %w", err)
		}
		out, err := json.Marshal(listed)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal dependencies: %w", err)
		}
		return textResult(out), nil, nil
	}
	deadline := time.Now().Add(c.timeout())
	resp, err := c.searchGraph(ctx, in.Query, gtypes.MaxSimilarityLimit)
	if prefixlist.IsResponseTooLarge(err) {
		resp, err = c.searchGraph(ctx, in.Query, maxGraphMatches)
	}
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
	c.addDependencyRows(ctx, deadline, in.Query, &result)
	out, err := json.Marshal(result)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal graph search result: %w", err)
	}
	return textResult(out), nil, nil
}

// searchGraph sends one GlobalSearchRequest for query at limit.
func (c *Component) searchGraph(ctx context.Context, query string, limit int) ([]byte, error) {
	data, err := json.Marshal(gtypes.GlobalSearchRequest{Query: query, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("marshal query: %w", err)
	}
	return c.request(ctx, "graph.query.searchGraph", data)
}

// fusionQuery sends a fusion.Request ({"query": ...}, plus the caller's
// repository) to a code-context / doc-context verb subject and returns the
// fusion.Response JSON with each identifiable node's repository added. Each
// verb applies its own default facet set server-side when Want is omitted. An
// unknown repository, an explicit "" included, comes back as a permanent
// invalid_request refusal naming the configured source systems.
func (c *Component) fusionQuery(ctx context.Context, call *mcp.CallToolRequest, subject, query string, repository *string) (*mcp.CallToolResult, any, error) {
	if query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	data, err := fusionRequestBody(query, repository)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal query: %w", err)
	}
	return c.fusionSend(ctx, call, subject, data)
}

// fusionSend sends a marshalled fusion request to a code-context / doc-context
// verb subject and returns the reply with each identifiable node's repository
// added, trimmed for an agent (trimReply).
func (c *Component) fusionSend(ctx context.Context, call *mcp.CallToolRequest, subject string, data []byte) (*mcp.CallToolResult, any, error) {
	resp, err := c.fusionRequest(ctx, subject, data)
	if err != nil {
		return nil, nil, err
	}
	return c.fusionResult(call, resp, false), nil, nil
}

// fusionRequest sends one encoded fusion request and returns the reply bytes.
func (c *Component) fusionRequest(ctx context.Context, subject string, data []byte) ([]byte, error) {
	resp, err := c.request(ctx, subject, data)
	if err != nil {
		return nil, fmt.Errorf("fusion query failed: %w", withCode(err))
	}
	return resp, nil
}

// withCode names a handler's error code, as the source tools do, so an agent can
// tell a permanent refusal (not_enabled) from an outage it may retry.
func withCode(err error) error {
	var ce *errs.ClassifiedError
	if errors.As(err, &ce) && ce.Code != "" {
		return fmt.Errorf("%s: %w", ce.Code, err)
	}
	return err
}

// pageArguments reads code_impact's offset and limit from the raw arguments as
// exact integers: an omitted one takes its default (offset 0, limit 25), and a
// null, a non-integer or an out-of-range value is refused.
func pageArguments(req *mcp.CallToolRequest) (offset, limit int64, ok bool) {
	offset, limit = 0, 25
	if req == nil || req.Params == nil || len(req.Params.Arguments) == 0 {
		return offset, limit, true
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(req.Params.Arguments, &args) != nil {
		return 0, 0, false
	}
	if raw, sent := args["offset"]; sent {
		if offset, ok = exactint.Parse(raw); !ok || offset < 0 {
			return 0, 0, false
		}
	}
	if raw, sent := args["limit"]; sent {
		if limit, ok = exactint.Parse(raw); !ok || limit < 1 || limit > 100 {
			return 0, 0, false
		}
	}
	return offset, limit, true
}
