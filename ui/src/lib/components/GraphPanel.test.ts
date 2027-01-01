import { render, screen, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { GraphQuery } from "$lib/api/graph";
import {
  parseFusionResponse,
  type FusionResponse,
} from "$lib/contracts/fusion";
import { FusionSearchError } from "$lib/api/search";
import type {
  GraphRendererFactory,
  GraphRendererSession,
} from "$lib/graph/renderer";
import type { CanonicalGraph } from "$lib/graph/model";
import { completeGraphResponse } from "../../tests/fixtures/graph";
import GraphPanel from "./GraphPanel.svelte";

const ready = {
  availability: "ready" as const,
  method: "POST",
  href: "/code-context/context",
};

class FakeRenderer implements GraphRendererSession {
  setGraph = vi.fn<(graph: CanonicalGraph) => void>();
  setSelection = vi.fn();
  kill = vi.fn();
  constructor(readonly select: (handle: string) => void) {}
}

function rendererFactory(renderers: FakeRenderer[]): GraphRendererFactory {
  return async (_container, _graph, onSelect) => {
    const renderer = new FakeRenderer(onSelect);
    renderers.push(renderer);
    return renderer;
  };
}

async function submitGraph(): Promise<void> {
  await userEvent.type(
    screen.getByRole("searchbox", { name: /graph query/i }),
    "Alpha",
  );
  await userEvent.click(
    screen.getByRole("button", { name: /investigate graph/i }),
  );
}

describe("GraphPanel", () => {
  it("does not request or infer a graph while the capability is unavailable", () => {
    const query = vi.fn();
    render(GraphPanel, {
      capability: {
        availability: "unsupported",
        reason: {
          code: "upstream_contract_pending",
          message: "Projection unavailable",
          retryable: false,
        },
      },
      errorContract: "1",
      graphContract: undefined,
      query,
    });
    expect(
      screen.getByRole("region", { name: /graph drill-down/i }),
    ).toHaveTextContent("Projection unavailable");
    expect(query).not.toHaveBeenCalled();
  });

  it("does not use a ready route without the advertised graph contract", () => {
    const query = vi.fn();
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: undefined,
      query,
    });
    expect(screen.getByText("Incompatible graph contract")).toBeInTheDocument();
    expect(
      screen.queryByRole("searchbox", { name: /graph query/i }),
    ).not.toBeInTheDocument();
    expect(query).not.toHaveBeenCalled();
  });

  it("keeps Sigma, accessible navigator, and detail selection synchronized", async () => {
    const renderers: FakeRenderer[] = [];
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi
        .fn()
        .mockResolvedValue(parseFusionResponse(completeGraphResponse)),
      rendererFactory: rendererFactory(renderers),
    });
    await submitGraph();
    const navigator = await screen.findByRole("list", {
      name: /graph entities/i,
    });
    expect(within(navigator).getAllByRole("button")).toHaveLength(3);
    expect(
      within(navigator).getByRole("button", { name: /^Alpha/ }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(
      screen.getByRole("region", { name: /selected entity details/i }),
    ).toHaveTextContent("org.platform.domain.system.type.instance");
    await vi.waitFor(() => expect(renderers).toHaveLength(1));
    expect(renderers[0]?.setGraph.mock.calls.at(-1)?.[0].edges).toHaveLength(4);

    const betaButton = within(navigator).getByRole("button", { name: /^Beta/ });
    betaButton.focus();
    await userEvent.keyboard("{Enter}");
    expect(
      screen.getByRole("region", { name: /selected entity details/i }),
    ).toHaveTextContent("Beta");
    expect(betaButton).toHaveAttribute("aria-pressed", "true");
    renderers[0]?.select("handle-a");
    await vi.waitFor(() =>
      expect(
        within(navigator).getByRole("button", { name: /^Alpha/ }),
      ).toHaveAttribute("aria-pressed", "true"),
    );
  });

  // spec: source-workbench / Capability-gated explicit directed graph projection
  it("replaces the graph and selection on each graph reply and keeps them otherwise", async () => {
    const answer = {
      contract_version: "2",
      provenance: "deterministic",
      truncated: false,
    };
    // Holds Beta, which the user has selected, and names Alpha without details.
    const gamma = parseFusionResponse({
      ...answer,
      nodes: [
        { name: "Beta", kind: "function", handle: "handle-b" },
        { name: "Gamma", kind: "function", handle: "handle-g" },
      ],
      graph: {
        nodes: [{ handle: "handle-b" }, { handle: "handle-g" }],
        edges: [
          {
            id: "handle-g|calls|handle-a",
            source: "handle-g",
            target: "handle-a",
            predicate: "calls",
            direction: "outgoing",
          },
        ],
        truncated: true,
      },
    });
    const alpha = parseFusionResponse(completeGraphResponse);
    const query = vi
      .fn()
      .mockResolvedValueOnce(alpha)
      .mockResolvedValueOnce(gamma)
      .mockResolvedValueOnce(
        parseFusionResponse({ ...answer, misses: [{ query: "Nope" }] }),
      )
      .mockResolvedValueOnce(
        parseFusionResponse({
          ...answer,
          deferred: true,
          defer_reason: "index_not_ready",
        }),
      )
      .mockRejectedValueOnce(new FusionSearchError("Broken", "bad", false))
      .mockReturnValueOnce(new Promise(() => {}))
      .mockResolvedValueOnce(alpha);
    const renderers: FakeRenderer[] = [];
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory(renderers),
    });
    const ask = async (text: string) => {
      const box = screen.getByRole("searchbox", { name: /graph query/i });
      await userEvent.clear(box);
      await userEvent.type(box, `${text}{Enter}`);
    };
    const entity = (name: RegExp) => screen.findByRole("button", { name });
    const shown = () => {
      const buttons = within(
        screen.getByRole("list", { name: /graph entities/i }),
      ).getAllByRole("button");
      const name = (button: HTMLElement) =>
        button.querySelector("strong")?.textContent;
      return {
        entities: buttons.map(name),
        selected: buttons
          .filter((button) => button.getAttribute("aria-pressed") === "true")
          .map(name),
        limits: screen.queryByRole("note", {
          name: "Limits of the graph shown",
        })?.textContent,
      };
    };

    await ask("Alpha");
    await userEvent.click(await entity(/^Beta/));
    expect(shown().selected).toEqual(["Beta"]);
    await vi.waitFor(() => expect(renderers).toHaveLength(1));

    await ask("Gamma");
    await entity(/^Gamma/);
    const gammaShown = {
      entities: ["Gamma", "Beta", "Unresolved: handle-a"],
      selected: ["Gamma"],
      limits: expect.stringContaining(
        "Some facts, relationships or evidence may be missing.",
      ),
    };
    expect(shown()).toEqual(gammaShown);
    expect(document.body).not.toHaveTextContent(/retry|retained/i);
    const drawn = renderers[0]?.setGraph.mock.calls.at(-1)?.[0];
    expect(drawn?.nodes.map((node) => node.handle)).toEqual([
      "handle-a",
      "handle-b",
      "handle-g",
    ]);
    expect(drawn?.edges.map((edge) => edge.id)).toEqual([
      "handle-g|calls|handle-a",
    ]);
    expect(
      screen.getByRole("region", { name: /selected entity details/i }),
    ).toHaveTextContent("handle-g → handle-a");

    await ask("Nope");
    await screen.findByText(/no governed graph entities matched/i);
    expect(shown()).toEqual(gammaShown);
    await ask("Later");
    await screen.findByText(/last graph query was deferred/i);
    expect(shown()).toEqual(gammaShown);
    await ask("Broken");
    await screen.findByRole("alert");
    expect(shown()).toEqual(gammaShown);
    await ask("Slow");
    await userEvent.click(await entity(/^Cancel$/));
    expect(shown()).toEqual(gammaShown);

    await ask("Alpha");
    await entity(/^Alpha/);
    expect(shown()).toEqual({
      entities: ["Alpha", "Beta", "Unresolved: missing-handle"],
      selected: ["Alpha"],
      limits: undefined,
    });
  });

  // spec: source-workbench / Capability-gated explicit directed graph projection
  it("resets the selection when the same query is run again", async () => {
    const query = vi
      .fn()
      .mockResolvedValue(parseFusionResponse(completeGraphResponse));
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    await userEvent.click(await screen.findByRole("button", { name: /^Beta/ }));
    expect(query).toHaveBeenCalledOnce();
    await userEvent.click(
      screen.getByRole("button", { name: /investigate graph/i }),
    );
    await vi.waitFor(() =>
      expect(screen.getByRole("button", { name: /^Alpha/ })).toHaveAttribute(
        "aria-pressed",
        "true",
      ),
    );
    expect(query).toHaveBeenCalledTimes(2);
  });

  // spec: source-workbench / Capability-gated explicit directed graph projection
  it("does not call the graph truncated when only the top-level flag is set", async () => {
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi
        .fn()
        .mockResolvedValue(
          parseFusionResponse({ ...completeGraphResponse, truncated: true }),
        ),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    await screen.findByRole("list", { name: /graph entities/i });
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });

  it("preserves a retryable classified graph error and retries", async () => {
    const query = vi
      .fn()
      .mockRejectedValueOnce(
        new FusionSearchError(
          "Graph index timed out",
          "upstream_timeout",
          true,
          504,
        ),
      )
      .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse));
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Graph index timed out");
    expect(alert).toHaveTextContent("upstream_timeout");
    await userEvent.click(
      screen.getByRole("button", { name: /retry graph query/i }),
    );
    expect(
      await screen.findByRole("list", { name: /graph entities/i }),
    ).toBeInTheDocument();
    expect(query).toHaveBeenCalledTimes(2);
  });

  it("retries the last errored query after the input is cleared, labeling the retry when it differs", async () => {
    const query = vi
      .fn()
      .mockRejectedValueOnce(
        new FusionSearchError(
          "Graph index timed out",
          "upstream_timeout",
          true,
          504,
        ),
      )
      .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse));
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    await screen.findByRole("alert");
    await userEvent.clear(
      screen.getByRole("searchbox", { name: /graph query/i }),
    );
    const retryButton = await screen.findByRole("button", {
      name: /retry graph query.*alpha/i,
    });
    await userEvent.click(retryButton);
    expect(query).toHaveBeenCalledTimes(2);
    expect(query.mock.calls[1]?.[1]).toBe("Alpha");
    expect(
      await screen.findByRole("list", { name: /graph entities/i }),
    ).toBeInTheDocument();
  });

  // spec: source-workbench / Readiness display refreshes
  it("keeps the graph and disables submit and retry while not ready", async () => {
    const query = vi
      .fn()
      .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse))
      .mockRejectedValueOnce(new FusionSearchError("Try later", "busy", true));
    const props = {
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    };
    const view = render(GraphPanel, { capability: ready, ...props });
    await submitGraph();
    await screen.findByRole("list", { name: /graph entities/i });
    await userEvent.click(
      screen.getByRole("button", { name: /investigate graph/i }),
    );
    const retry = await screen.findByRole("button", {
      name: /retry graph query/i,
    });
    await view.rerender({
      capability: { ...ready, availability: "not_ready" },
      ...props,
    });
    expect(
      screen.getByRole("list", { name: /graph entities/i }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Query results. Readiness checks do not refresh these results.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /investigate graph/i }),
    ).toBeDisabled();
    expect(retry).toBeDisabled();
  });

  it("does not offer retry for a nonretryable classified graph error", async () => {
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi
        .fn()
        .mockRejectedValue(
          new FusionSearchError("Bad graph query", "invalid_query", false, 400),
        ),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Bad graph query");
    expect(alert).toHaveTextContent("invalid_query");
    expect(
      screen.queryByRole("button", { name: /retry graph query/i }),
    ).not.toBeInTheDocument();
  });

  it.each([
    { graphContract: "2", errorContract: "1", changed: "graph" },
    { graphContract: "1", errorContract: "2", changed: "error" },
  ])(
    "aborts, resets, and suppresses retained state when the $changed contract changes",
    async (nextContracts) => {
      let resolvePending:
        ((value: ReturnType<typeof parseFusionResponse>) => void) | undefined;
      let pendingSignal: AbortSignal | undefined;
      const query = vi
        .fn()
        .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse))
        .mockImplementationOnce(
          (
            _href: string,
            _query: string,
            _contract: string | undefined,
            signal: AbortSignal,
          ) => {
            pendingSignal = signal;
            return new Promise<ReturnType<typeof parseFusionResponse>>(
              (resolve) => {
                resolvePending = resolve;
              },
            );
          },
        );
      const view = render(GraphPanel, {
        capability: ready,
        errorContract: "1",
        graphContract: "1",
        query,
        rendererFactory: rendererFactory([]),
      });
      await submitGraph();
      await screen.findByRole("list", { name: /graph entities/i });
      await userEvent.click(
        screen.getByRole("button", { name: /investigate graph/i }),
      );
      expect(pendingSignal?.aborted).toBe(false);

      await view.rerender({
        capability: ready,
        errorContract: nextContracts.errorContract,
        graphContract: nextContracts.graphContract,
        query,
        rendererFactory: rendererFactory([]),
      });
      expect(pendingSignal?.aborted).toBe(true);
      expect(
        screen.queryByRole("list", { name: /graph entities/i }),
      ).not.toBeInTheDocument();

      resolvePending?.(parseFusionResponse(completeGraphResponse));
      await Promise.resolve();
      expect(
        screen.queryByRole("list", { name: /graph entities/i }),
      ).not.toBeInTheDocument();
    },
  );

  // spec: source-workbench / Readiness display refreshes
  it.each([
    [
      {
        contract_version: "2",
        deferred: true,
        defer_reason: "index_not_ready",
        provenance: "deterministic",
        nodes: [],
        truncated: false,
      },
      /last graph query was deferred: index not ready.*retained.*retry/i,
    ],
    [
      {
        contract_version: "2",
        provenance: "deterministic",
        nodes: [],
        misses: [{ query: "Alpha", did_you_mean: ["Alfa"] }],
        truncated: false,
      },
      /no governed graph entities.*Alfa/i,
    ],
  ])(
    "renders a valid no-graph fusion envelope truthfully",
    async (value, message) => {
      const props = {
        errorContract: "1",
        graphContract: "1",
        query: vi.fn().mockResolvedValue(parseFusionResponse(value)),
        rendererFactory: rendererFactory([]),
      };
      const view = render(GraphPanel, { capability: ready, ...props });
      await submitGraph();
      expect(await screen.findByRole("status")).toHaveTextContent(message);
      for (const availability of ["not_ready", "ready"] as const) {
        await view.rerender({
          capability: { ...ready, availability },
          ...props,
        });
        expect(screen.getByRole("status")).toHaveTextContent(message);
        expect(
          screen.getByText(
            "Query results. Readiness checks do not refresh these results.",
          ),
        ).toBeInTheDocument();
      }
      expect(props.query).toHaveBeenCalledOnce();
      expect(
        screen.queryByRole("list", { name: /graph entities/i }),
      ).not.toBeInTheDocument();
    },
  );

  it("renders node, fact, and edge truncation evidence", async () => {
    const value = {
      ...completeGraphResponse,
      graph: {
        ...completeGraphResponse.graph,
        truncated: true,
        nodes: completeGraphResponse.graph.nodes.map((node, nodeIndex) =>
          nodeIndex === 0
            ? {
                ...node,
                facts_truncated: true,
                facts_dropped: 3,
                facts: node.facts.map((fact, factIndex) =>
                  factIndex === 0 ? { ...fact, truncated: true } : fact,
                ),
              }
            : node,
        ),
        edges: completeGraphResponse.graph.edges.map((edge, edgeIndex) =>
          edgeIndex === 0 ? { ...edge, truncated: true } : edge,
        ),
      },
    };
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi.fn().mockResolvedValue(parseFusionResponse(value)),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const detail = await screen.findByRole("region", {
      name: /selected entity details/i,
    });
    expect(detail).toHaveTextContent("3 facts were omitted");
    expect(detail).toHaveTextContent("Fact evidence was truncated");
    expect(detail).toHaveTextContent("Relationship evidence was truncated");
  });

  it("shows every explicit unresolved opaque handle verbatim", async () => {
    const value = {
      ...completeGraphResponse,
      graph: {
        ...completeGraphResponse.graph,
        edges: [
          ...completeGraphResponse.graph.edges,
          {
            id: "handle-b|calls|other-missing-handle",
            source: "handle-b",
            target: "other-missing-handle",
            predicate: "calls",
            direction: "outgoing",
          },
        ],
      },
    };
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi.fn().mockResolvedValue(parseFusionResponse(value)),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const navigator = await screen.findByRole("list", {
      name: /graph entities/i,
    });
    expect(
      within(navigator).getByText("Unresolved: missing-handle"),
    ).toBeVisible();
    expect(
      within(navigator).getByText("Unresolved: other-missing-handle"),
    ).toBeVisible();
  });

  it("groups unresolved endpoints below resolved entities, labels builtin/external markers, and selects the queried symbol", async () => {
    const value = {
      ...completeGraphResponse,
      graph: {
        ...completeGraphResponse.graph,
        edges: [
          ...completeGraphResponse.graph.edges,
          {
            id: "handle-b|calls|builtin:len",
            source: "handle-b",
            target: "builtin:len",
            predicate: "calls",
            direction: "outgoing",
          },
        ],
      },
    };
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi.fn().mockResolvedValue(parseFusionResponse(value)),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const navigator = await screen.findByRole("list", {
      name: /graph entities/i,
    });
    expect(
      within(navigator).getByText("Resolved entities (2)"),
    ).toBeInTheDocument();
    expect(
      within(navigator).getByText("Unresolved endpoints (2)"),
    ).toBeInTheDocument();
    expect(within(navigator).getByText("Builtin: len")).toBeInTheDocument();
    const buttons = within(navigator).getAllByRole("button");
    // Within each group, order is the canonical graph's stable handle sort
    // ("builtin:len" < "missing-handle"), not insertion order.
    expect(buttons.map((button) => button.textContent)).toEqual([
      expect.stringContaining("Alpha"),
      expect.stringContaining("Beta"),
      expect.stringContaining("Builtin: len"),
      expect.stringContaining("Unresolved: missing-handle"),
    ]);
    expect(buttons[0]).toHaveAttribute("aria-pressed", "true");
    expect(buttons[2]).toHaveAttribute("aria-pressed", "false");
    expect(buttons[3]).toHaveAttribute("aria-pressed", "false");
  });

  // spec: source-workbench / Drill-down presents resolved knowledge first
  it("never auto-selects an unresolved endpoint when no resolved node is present", async () => {
    const value = {
      contract_version: "2",
      provenance: "deterministic",
      nodes: [],
      graph: {
        nodes: [],
        edges: [
          {
            id: "handle-a|calls|builtin:len",
            source: "handle-a",
            target: "builtin:len",
            predicate: "calls",
            direction: "outgoing",
          },
        ],
        truncated: false,
      },
      truncated: false,
    };
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi.fn().mockResolvedValue(parseFusionResponse(value)),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const navigator = await screen.findByRole("list", {
      name: /graph entities/i,
    });
    for (const button of within(navigator).getAllByRole("button"))
      expect(button).toHaveAttribute("aria-pressed", "false");
    expect(
      screen.getByRole("region", { name: /selected entity details/i }),
    ).toHaveTextContent(
      "Select an entity to inspect its supplied facts and relationships.",
    );
  });

  it("reports renderer initialization failure while preserving the accessible surface", async () => {
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi
        .fn()
        .mockResolvedValue(parseFusionResponse(completeGraphResponse)),
      rendererFactory: async () => {
        throw new Error("WebGL blocked");
      },
    });
    await submitGraph();
    expect(
      await screen.findByRole("alert", { name: /graph visualization/i }),
    ).toHaveTextContent(/visualization unavailable/i);
    expect(
      screen.getByRole("list", { name: /graph entities/i }),
    ).toBeInTheDocument();
  });

  // spec: source-workbench / Truthful evidence presentation
  it("refreshes the renderer when stable entities get new evidence and kills it on unmount", async () => {
    const secondValue = structuredClone(completeGraphResponse);
    secondValue.graph.edges[0].evidence = [{ source: "ast", confidence: 0.4 }];
    const query = vi
      .fn()
      .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse))
      .mockResolvedValueOnce(parseFusionResponse(secondValue));
    const renderers: FakeRenderer[] = [];
    const view = render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory(renderers),
    });
    await submitGraph();
    await vi.waitFor(() => expect(renderers).toHaveLength(1));
    await userEvent.click(
      screen.getByRole("button", { name: /investigate graph/i }),
    );
    await vi.waitFor(() =>
      expect(renderers[0]?.setGraph).toHaveBeenCalledTimes(2),
    );
    expect(
      screen.getByRole("region", { name: /selected entity details/i }),
    ).toHaveTextContent("Confidence 0.4");
    view.unmount();
    expect(renderers[0]?.kill).toHaveBeenCalledOnce();
  });

  // spec: source-workbench / Truthful evidence presentation
  it("keeps each caveat with its own answer", async () => {
    const reply = {
      contract_version: "2",
      provenance: "deterministic",
      truncated: false,
    };
    const query = vi
      .fn()
      .mockResolvedValueOnce(
        parseFusionResponse({
          ...completeGraphResponse,
          unhydrated: [{ handle: "opaque-1", reason: "error" }],
        }),
      )
      .mockResolvedValueOnce(
        parseFusionResponse({
          ...reply,
          misses: [{ query: "Alpha" }],
          bodies_not_indexed: 3,
        }),
      )
      .mockRejectedValueOnce(new FusionSearchError("Try later", "busy", true))
      .mockResolvedValueOnce(parseFusionResponse(completeGraphResponse));
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    });
    const graphCaveat = { name: "Limits of the graph shown" };
    const queryCaveat = { name: "Limits of the last query's answer" };
    const investigate = () =>
      userEvent.click(
        screen.getByRole("button", { name: /investigate graph/i }),
      );

    await submitGraph();
    expect(await screen.findByRole("note", graphCaveat)).toHaveTextContent(
      "1 match could not be read and is not shown (1 read error).",
    );
    expect(screen.queryByRole("note", queryCaveat)).not.toBeInTheDocument();

    await investigate();
    const missed = await screen.findByRole("note", queryCaveat);
    expect(missed).toHaveTextContent(
      "The word index lacked the full text of 3 entities. A word search could miss matches in that text.",
    );
    expect(missed).not.toHaveTextContent("could not be read");
    expect(screen.getByRole("note", graphCaveat)).toHaveTextContent(
      "1 match could not be read and is not shown (1 read error).",
    );

    // A failed query is no answer: it drops the miss and leaves the graph.
    await investigate();
    await screen.findByRole("alert");
    expect(screen.queryByRole("note", queryCaveat)).not.toBeInTheDocument();
    expect(screen.getByRole("note", graphCaveat)).toBeInTheDocument();

    await investigate();
    await vi.waitFor(() =>
      expect(screen.queryByRole("note")).not.toBeInTheDocument(),
    );
  });

  // spec: source-workbench / Truthful evidence presentation
  it("drops both caveats with the graph when the contract changes", async () => {
    const query = vi
      .fn()
      .mockResolvedValueOnce(
        parseFusionResponse({
          ...completeGraphResponse,
          unhydrated: [{ handle: "opaque-1", reason: "error" }],
        }),
      )
      .mockResolvedValueOnce(
        parseFusionResponse({
          contract_version: "2",
          provenance: "deterministic",
          truncated: false,
          misses: [{ query: "Alpha" }],
          bodies_not_indexed: 3,
        }),
      );
    const props = {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
    };
    const view = render(GraphPanel, props);
    await submitGraph();
    await screen.findByRole("note");
    await userEvent.click(
      screen.getByRole("button", { name: /investigate graph/i }),
    );
    await vi.waitFor(() => expect(screen.getAllByRole("note")).toHaveLength(2));

    await view.rerender({ ...props, errorContract: "2" });
    expect(
      screen.getByRole("button", { name: /investigate graph/i }),
    ).toBeEnabled();
    expect(screen.queryAllByRole("note")).toEqual([]);
  });

  // spec: source-workbench / Truthful evidence presentation
  it("does not blame the index when every match failed to load", async () => {
    render(GraphPanel, {
      capability: ready,
      errorContract: "1",
      graphContract: "1",
      query: vi.fn().mockResolvedValue(
        parseFusionResponse({
          contract_version: "2",
          provenance: "deterministic",
          truncated: false,
          deferred: true,
          defer_reason: "all_seeds_unhydrated",
          unhydrated: [{ handle: "opaque-1", reason: "error" }],
        }),
      ),
      rendererFactory: rendererFactory([]),
    });
    await submitGraph();
    const status = await screen.findByRole("status");
    expect(status).toHaveTextContent(
      /matches were found but none could be read/i,
    );
    expect(status).not.toHaveTextContent(/index is ready/i);
    expect(screen.getByRole("note")).toHaveTextContent("1 read error");
  });

  const passage = "acme.p.repo.web.chunk.guide_2emd_230000";
  const symbol = "acme.p.repo.golang.function.main-go-Start";
  const documents = {
    availability: "partial" as const,
    method: "POST",
    href: "/doc-context/context",
  };
  const one = (handle: string) =>
    parseFusionResponse({
      contract_version: "2",
      provenance: "deterministic",
      nodes: [{ name: `Name of ${handle}`, handle }],
      graph: { nodes: [{ handle }], truncated: false },
      truncated: false,
    });
  const panel = (query: GraphQuery, props: Record<string, unknown> = {}) =>
    render(GraphPanel, {
      capability: ready,
      documents,
      errorContract: "1",
      graphContract: "1",
      query,
      rendererFactory: rendererFactory([]),
      ...props,
    });

  // spec: source-workbench / A result opens in the graph view
  it.each([
    [symbol, "/code-context/context"],
    [passage, "/doc-context/context"],
  ])(
    "opens %s through %s, selects it and takes the focus",
    async (id, href) => {
      const query = vi.fn<GraphQuery>().mockResolvedValue(one(id));
      const view = panel(query);
      await view.component.openEntity(id);
      expect(query).toHaveBeenCalledExactlyOnceWith(
        href,
        id,
        "1",
        expect.any(AbortSignal),
      );
      const input = screen.getByRole("searchbox", { name: /graph query/i });
      expect(input).toHaveValue(id);
      expect(input).toHaveFocus();
      expect(
        screen.getByRole("button", { name: new RegExp(`Name of ${id}`) }),
      ).toHaveAttribute("aria-pressed", "true");
    },
  );

  // spec: source-workbench / A result opens in the graph view
  it("keeps the shown graph until a document's reply brings another", async () => {
    let answer!: (response: FusionResponse) => void;
    const query = vi
      .fn<GraphQuery>()
      .mockResolvedValueOnce(one(symbol))
      .mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    const view = panel(query);
    await view.component.openEntity(symbol);
    const opening = view.component.openEntity(passage);
    const shown = (id: string) =>
      screen.queryByRole("button", { name: new RegExp(`Name of ${id}`) });
    await screen.findByRole("status");
    expect(shown(symbol)).toBeInTheDocument();
    answer(one(passage));
    await opening;
    await vi.waitFor(() => expect(shown(passage)).toBeInTheDocument());
    expect(shown(symbol)).not.toBeInTheDocument();
  });

  // spec: source-workbench / A result opens in the graph view
  it("retries a failed document through the document route", async () => {
    const query = vi
      .fn<GraphQuery>()
      .mockRejectedValueOnce(new FusionSearchError("Try later", "busy", true))
      .mockResolvedValueOnce(one(passage));
    const view = panel(query);
    await view.component.openEntity(passage);
    await userEvent.click(
      await screen.findByRole("button", { name: /retry graph query/i }),
    );
    expect(query.mock.calls.map(([href]) => href)).toEqual([
      "/doc-context/context",
      "/doc-context/context",
    ]);
  });

  // spec: source-workbench / A result opens in the graph view
  it("gates each query by its own route", async () => {
    const query = vi.fn<GraphQuery>().mockResolvedValue(one(passage));
    const view = panel(query, {
      capability: { ...ready, availability: "not_ready" },
    });
    await view.component.openEntity(symbol);
    expect(query).not.toHaveBeenCalled();
    await view.component.openEntity(passage);
    expect(query).toHaveBeenCalledOnce();
  });
});
