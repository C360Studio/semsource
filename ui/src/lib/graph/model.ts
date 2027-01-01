import type { FusionNode } from "$lib/contracts/fusion";
import type {
  GraphEdge,
  GraphFact,
  GraphProjection,
} from "$lib/contracts/graph";

export interface CanonicalGraphNode {
  handle: string;
  resolved: boolean;
  name?: string;
  kind?: string;
  path?: string;
  facts: GraphFact[];
  factsTruncated: boolean;
  factsDropped: number;
}

export interface CanonicalGraph {
  nodes: CanonicalGraphNode[];
  edges: GraphEdge[];
}

export function emptyGraph(): CanonicalGraph {
  return { nodes: [], edges: [] };
}

function sorted<T>(items: Iterable<T>, key: (item: T) => string): T[] {
  return [...items].sort((left, right) => key(left).localeCompare(key(right)));
}

function incomingNodes(
  projection: GraphProjection,
  responseNodes: FusionNode[],
): Map<string, CanonicalGraphNode> {
  const metadata = new Map(
    responseNodes
      .filter((node) => node.handle)
      .map((node) => [node.handle as string, node]),
  );
  const nodes = new Map<string, CanonicalGraphNode>();
  for (const node of projection.nodes) {
    const detail = metadata.get(node.handle);
    nodes.set(node.handle, {
      handle: node.handle,
      resolved: true,
      name: detail?.name,
      kind: detail?.kind,
      path: detail?.path,
      facts: node.facts,
      factsTruncated: node.facts_truncated,
      factsDropped: node.facts_dropped,
    });
  }
  for (const edge of projection.edges) {
    for (const handle of [edge.source, edge.target]) {
      if (!nodes.has(handle)) {
        nodes.set(handle, {
          handle,
          resolved: false,
          facts: [],
          factsTruncated: false,
          factsDropped: 0,
        });
      }
    }
  }
  return nodes;
}

/** Builds the displayed graph from one reply alone; earlier replies add nothing. */
export function buildGraph(
  projection: GraphProjection,
  responseNodes: FusionNode[],
): CanonicalGraph {
  return {
    nodes: sorted(
      incomingNodes(projection, responseNodes).values(),
      (node) => node.handle,
    ),
    edges: sorted(projection.edges, (edge) => edge.id),
  };
}
