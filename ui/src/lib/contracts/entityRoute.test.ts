import { describe, expect, it } from "vitest";
import type { WorkbenchCapabilities } from "./capabilities";
import { fullEntityId, graphRoute, graphRoutes } from "./entityRoute";

const own = "acme.semsource-1a2b3c.repo.";

describe("graphRoute", () => {
  // spec: source-workbench / A result opens in the graph view
  it.each([
    ["golang.function.main-go-Start", "graph_projection"],
    ["java.class.A-java-A", "graph_projection"],
    ["web.chunk.guide_2emd_230000", "doc_context"],
    ["web.doc.guide_2emd", "doc_context"],
    ["config.dependency.cd9b748a", "doc_context"],
    ["git.commit.abc", undefined],
    ["media.video.abc", undefined],
    ["code.folder.ctl", undefined],
    ["code.repository.repo", undefined],
  ])("sends %s to %s", (tail, route) => {
    expect(graphRoute(own + tail)).toBe(route);
  });

  // spec: source-workbench / A result opens in the graph view
  it.each([
    "golang.function.main-go-Start",
    "docs/guide.md#12",
    "acme.p.repo.golang.function",
    "acme.p.repo.golang..x",
    "How. do. I. set. it. up",
    own + "golang.function.x.y",
  ])("takes %s for no full ID", (value) => {
    expect(graphRoute(value)).toBeUndefined();
  });
});

describe("fullEntityId", () => {
  const short = "golang.function.main-go-Start";
  const fullIds = {
    a: { [short]: `acme.p.a.${short}` },
    b: { [short]: `acme.p.b.${short}` },
  };
  // spec: source-workbench / A result opens in the graph view
  it("takes the ID of the result's own repository", () => {
    expect(fullEntityId("handle", short, "b", fullIds)).toBe(
      `acme.p.b.${short}`,
    );
  });

  // spec: source-workbench / A result opens in the graph view
  it("knows none for a short ID without its entry", () => {
    expect(fullEntityId("handle", short, "c", fullIds)).toBeUndefined();
    expect(fullEntityId("handle", short, undefined, fullIds)).toBeUndefined();
    expect(fullEntityId("handle", short, "a", {})).toBeUndefined();
  });

  // spec: source-workbench / A result opens in the graph view
  it("reads only fields that name an entity", () => {
    const id = own + short;
    for (const field of ["handle", "id", "from_id", "entity_id"])
      expect(fullEntityId(field, id, undefined, {})).toBe(id);
    for (const field of ["name", "label", "identity", undefined])
      expect(fullEntityId(field, id, undefined, {})).toBeUndefined();
    expect(fullEntityId("id", 7, undefined, {})).toBeUndefined();
  });
});

describe("graphRoutes", () => {
  const route = (href: string, availability = "ready", message?: string) => ({
    availability,
    method: "POST",
    href,
    reason: message && { code: "x", message, retryable: true },
  });
  const routes = (
    graph: unknown,
    documents: unknown,
    fusion_graph_projection: string | undefined = "1",
  ) =>
    graphRoutes({
      queries: { graph_projection: graph, doc_context: documents },
      contracts: { fusion_graph_projection },
    } as unknown as WorkbenchCapabilities);
  const code = route("/code");
  const docs = route("/docs");

  // spec: source-workbench / A result opens in the graph view
  it("gives each route its own state; partial is usable", () => {
    expect(routes(code, route("/docs", "partial", "Words off"))).toEqual({
      graph_projection: {},
      doc_context: {},
    });
    expect(routes(route("/code", "not_ready", "Building"), docs)).toEqual({
      graph_projection: { waiting: "Building" },
      doc_context: {},
    });
  });

  // spec: source-workbench / A result opens in the graph view
  it("gives none the panel could not show a graph for", () => {
    expect(routes(undefined, docs)).toEqual({});
    expect(routes(route("/code", "unsupported"), docs)).toEqual({});
    expect(routes(route("https://other.example/x"), docs)).toEqual({});
    expect(
      graphRoutes({
        queries: { graph_projection: code, doc_context: docs },
        contracts: {},
      } as unknown as WorkbenchCapabilities),
    ).toEqual({});
    expect(routes(code, undefined)).toEqual({ graph_projection: {} });
  });
});
