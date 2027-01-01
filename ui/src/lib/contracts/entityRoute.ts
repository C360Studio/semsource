import { isSameOriginRelativeHref } from "$lib/api/search";
import type { Capability, WorkbenchCapabilities } from "./capabilities";

/** The advertised query that draws an entity's graph. */
export type GraphRoute = "graph_projection" | "doc_context";
/** Repository to short ID to full ID, as the gateway sends it on request. */
export type FullIds = Record<string, Record<string, string>>;
/** Each route a result can open through; `waiting` is why it cannot be used yet. */
export type GraphRoutes = Partial<Record<GraphRoute, { waiting?: string }>>;

/** How a reply's results open in the graph view. */
export interface EntityOpener {
  fullIds: FullIds;
  routes: GraphRoutes;
  open: (id: string) => void;
}

/**
 * The route for a full entity ID, or undefined when the value is none or no
 * route draws its kind. Only the domain, the fourth of six segments, is read.
 */
export function graphRoute(id: string): GraphRoute | undefined {
  const segments = id.split(".");
  if (segments.length !== 6 || /\s/.test(id) || segments.includes(""))
    return undefined;
  const domain = segments[3];
  if (domain === "web" || domain === "config") return "doc_context";
  // Commits, media, folders and repositories: no lens takes them.
  if (["git", "media", "code"].includes(domain)) return undefined;
  return "graph_projection";
}

/** The full entity ID a reply field names, when it is known. */
export function fullEntityId(
  field: string | undefined,
  value: unknown,
  repository: unknown,
  fullIds: FullIds,
): string | undefined {
  if (typeof value !== "string" || !field || !/^(handle|id|.+_id)$/.test(field))
    return undefined;
  const id =
    (typeof repository === "string"
      ? fullIds[repository]?.[value]
      : undefined) ?? value;
  return graphRoute(id) ? id : undefined;
}

/** The routes that any result in a reply opens through. */
export function routesInReply(
  reply: unknown,
  fullIds: FullIds,
): Set<GraphRoute> {
  const found = new Set<GraphRoute>();
  const walk = (value: unknown): void => {
    if (typeof value !== "object" || value === null) return;
    const repository = (value as Record<string, unknown>).repository;
    for (const [field, item] of Object.entries(value)) {
      const id = fullEntityId(field, item, repository, fullIds);
      if (id) found.add(graphRoute(id) as GraphRoute);
      walk(item);
    }
  };
  walk(reply);
  return found;
}

export function routeAdvertised(capability: Capability | undefined): boolean {
  return (
    capability?.method === "POST" &&
    isSameOriginRelativeHref(capability.href) &&
    capability.availability !== "unsupported"
  );
}

/** `partial` is usable: word search is off, and an ID still answers. */
export function routeUsable(capability: Capability | undefined): boolean {
  return (
    routeAdvertised(capability) && capability?.availability !== "not_ready"
  );
}

/** The routes the graph panel can use; none when it cannot show a graph at all. */
export function graphRoutes(capabilities: WorkbenchCapabilities): GraphRoutes {
  const { queries, contracts } = capabilities;
  const routes: GraphRoutes = {};
  if (
    contracts.fusion_graph_projection !== "1" ||
    !routeAdvertised(queries.graph_projection)
  )
    return routes;
  for (const route of ["graph_projection", "doc_context"] as const) {
    const capability = queries[route];
    if (!routeAdvertised(capability)) continue;
    routes[route] = routeUsable(capability)
      ? {}
      : { waiting: capability?.reason?.message ?? "This route is not ready." };
  }
  return routes;
}
