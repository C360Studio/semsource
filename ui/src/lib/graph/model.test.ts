import { describe, expect, it } from "vitest";
import { parseFusionResponse } from "$lib/contracts/fusion";
import { completeGraphResponse } from "../../tests/fixtures/graph";
import { buildGraph } from "./model";

describe("buildGraph", () => {
  // spec: source-workbench / Capability-gated explicit directed graph projection
  it("creates unresolved stubs only for explicit edge endpoints and sorts by identity", () => {
    const value = structuredClone(completeGraphResponse);
    value.graph.nodes.reverse();
    value.graph.edges.reverse();
    const response = parseFusionResponse(value);
    const graph = buildGraph(response.graph!, response.nodes);
    expect(graph.nodes.map((node) => [node.handle, node.resolved])).toEqual([
      ["handle-a", true],
      ["handle-b", true],
      ["missing-handle", false],
    ]);
    expect(graph.edges.map((edge) => edge.id)).toEqual([
      "handle-a|calls|handle-b",
      "handle-a|imports|handle-b",
      "handle-a|returns|missing-handle",
      "handle-b|references|handle-a",
    ]);
  });
});
