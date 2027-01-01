package mcpgateway

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestGraphSearchTakesExactlyOneArgument: argument validation happens before the NATS
// request, so the caller gets a usable message instead of a transport failure.
// spec: graphrag-access / A project's declared dependencies are listed on request
func TestGraphSearchTakesExactlyOneArgument(t *testing.T) {
	cs := connect(t, newTestComponent(nil))

	for _, args := range []map[string]any{
		{}, {"query": ""}, {"query": " ", "dependencies_of": " "}, {"query": "how", "dependencies_of": "h2"},
	} {
		res := callTool(t, cs, "graph_search", args)
		if !res.IsError {
			t.Fatalf("%v was accepted: %+v", args, res)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(text, "send exactly one of query and dependencies_of") {
			t.Errorf("%v: the error does not say what to send: %s", args, text)
		}
	}
}

// TestGraphToolDescriptionsStayHonest pins the description contract. These tools
// are reachable on stacks that provide neither clustering nor an LLM, so a
// description that promises community reasoning or query understanding
// unconditionally is a claim the running configuration may not be able to keep.
// spec: graphrag-access / An answer discloses how far it escalated
// spec: graphrag-access / One entity type does not fill the whole match list
func TestGraphToolDescriptionsStayHonest(t *testing.T) {
	cs := connect(t, newTestComponent(nil))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	descriptions := make(map[string]string, len(res.Tools))
	for _, tool := range res.Tools {
		descriptions[tool.Name] = tool.Description
	}

	search, ok := descriptions["graph_search"]
	if !ok {
		t.Fatal("graph_search is not registered")
	}
	// It must advertise the disclosure, or an agent has no reason to read it,
	// and say it searches words: the substrate understands no meaning, so a
	// description implying query understanding promises what it cannot keep.
	for _, want := range []string{"retrieval", "word search", "never LLM-synthesized",
		// #809: the selection rule and what the substrate's counts describe.
		"select up to 25 matches in rank order, initially taking up to 12 per type",
		"highest-ranked skipped matches regardless of type", "original rank order",
		"describe the fetched set, which can exceed the displayed list"} {
		if !strings.Contains(search, want) {
			t.Errorf("graph_search description missing %q: %s", want, search)
		}
	}
	// It must draw the line against code_search, which is the tool an agent
	// would otherwise reach for with the same query.
	if !strings.Contains(search, "code_search") {
		t.Errorf("graph_search description does not distinguish itself from code_search: %s", search)
	}
}

// TestTierOneDescriptionsStateTheMergedScale: at tier 1 a score is a merged
// rank score, at most 2/61, not a word-index score, so a client thresholding
// on the word scale breaks. The descriptions must say so, and say where seeds
// came from and when a merge was not honoured.
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: graph_search discloses the merged answer at Tier 1
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: Fusion tools disclose where Tier 1 seeds came from
func TestTierOneDescriptionsStateTheMergedScale(t *testing.T) {
	cs := connect(t, newTestComponent(nil))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	descriptions := make(map[string]string, len(res.Tools))
	for _, tool := range res.Tools {
		descriptions[tool.Name] = tool.Description
	}
	want := map[string][]string{
		"graph_search": {"tier 1", "2/61", "not the word scale", "word_rank", "vector_rank", "when merge.honoured", "honoured false"},
		"code_search":  {"Tier 1", "`provenance`", "`similarity`", "2/61"},
		"code_context": {"Tier 1", "`provenance`", "`similarity`", "2/61"},
		"doc_context":  {"Tier 1", "`provenance`", "`similarity`", "2/61"},
	}
	for tool, fragments := range want {
		for _, fragment := range fragments {
			if !strings.Contains(descriptions[tool], fragment) {
				t.Errorf("%s description missing %q: %s", tool, fragment, descriptions[tool])
			}
		}
	}
}
