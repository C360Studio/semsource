package mcpgateway

import (
	"context"
	"encoding/json"
	"sort"
	"testing"
)

// toolsListBudgetBytes caps the serialized tools/list payload (#126). Every
// registered tool ships its name, description, and full derived JSON Schema to
// the client on session init and rides in the model's context for the entire
// session — this is standing per-session overhead, paid whether or not a tool
// is used. Measured 2026-08-12: 9 tools, ~7.1 KB. The ceiling leaves ~1 KB of
// headroom so a growing description trips review before it trips an agent's
// context budget; raising it must be a deliberate act with the per-tool
// breakdown from this test's log in hand, never a silent drift.
//
// Raised 2026-12-03 from 8192 for #529 (openspec change mcp-read-tool-contract,
// D1/D2): main measured 8,189 B (after #546); the optional `repository` argument on
// code_context, code_impact, code_search and doc_context (+119 B schema each)
// and a sentence naming it in each description brought it to 9,017 B
// (code_impact 1,135, code_context 878, code_search 849, doc_context 743). The
// new ceiling keeps about 1.2 KB of headroom, as the first one did; #534 and
// #539 add arguments under the same change and re-measure against it.
// With #534's code_impact page and #539's limit and bodies on code_search and
// doc_context it measures 9,860 B (code_impact 1,271, code_search 1,050,
// doc_context 978) under this ceiling.
//
// Raised 2026-12-13 from 10240 for #670 (openspec change
// go-type-dependents-incomplete; the judge's option A on PR #690): after #673's
// source_status description, the code_impact sentence saying complete false can
// also mean note names uses the index does not link brought it to 10,285 B
// (add_source 1,932, code_impact 1,447, graph_search 1,226, source_status
// 1,186, doc_context 1,103, code_search 1,050, code_context 923, code_changes
// 773, remove_source 625). The new ceiling restores about 1 KB of headroom.
//
// Raised 2027-01-01 from 11264 for #958 (openspec change
// project-dependencies-over-mcp, D1): main measured 11,182 B; graph_search's
// `dependencies_of` argument and the sentence naming it brought it to 11,507 B
// (graph_search 2,066, add_source 1,938, code_impact 1,626, code_search 1,285,
// source_status 1,186, doc_context 1,079, code_context 909, code_changes 773,
// remove_source 625).
const toolsListBudgetBytes = 12288

// TestToolsListSchemaBudget measures the serialized size of every registered
// tool (as an MCP client receives it) and fails when the total exceeds the
// budget. The per-tool breakdown is logged largest-first so the offender is
// named, not hunted.
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: graph_search discloses the merged answer at Tier 1
func TestToolsListSchemaBudget(t *testing.T) {
	cs := connect(t, newTestComponent(nil))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) == 0 {
		t.Fatal("no tools registered")
	}

	type row struct {
		name  string
		total int
		desc  int
	}
	rows := make([]row, 0, len(res.Tools))
	total := 0
	for _, tool := range res.Tools {
		b, err := json.Marshal(tool)
		if err != nil {
			t.Fatalf("marshal tool %s: %v", tool.Name, err)
		}
		rows = append(rows, row{name: tool.Name, total: len(b), desc: len(tool.Description)})
		total += len(b)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].total > rows[j].total })

	// Gate on the marshalled result, not the per-tool sum: the list framing
	// rides the wire too, and a sum under-counts it.
	wire, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal tools/list: %v", err)
	}
	total = len(wire)

	for _, r := range rows {
		t.Logf("%-16s %5d B (description %4d B, schema+envelope %4d B)", r.name, r.total, r.desc, r.total-r.desc)
	}
	t.Logf("tools/list result: %d bytes across %d tools (budget %d)", total, len(rows), toolsListBudgetBytes)

	if total > toolsListBudgetBytes {
		t.Errorf("tools/list = %d bytes, over the %d-byte budget: trim the largest tools above or raise the budget deliberately (#126)",
			total, toolsListBudgetBytes)
	}
}
