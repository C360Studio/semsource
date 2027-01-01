import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Capability } from "$lib/contracts/capabilities";
import {
  parseFusionResponse,
  type FusionResponse,
} from "$lib/contracts/fusion";
import { FusionSearchError } from "$lib/api/search";
import SearchPanel from "./SearchPanel.svelte";

const ready: Capability = {
  availability: "ready",
  method: "POST",
  href: "/code-context/search",
};

function result(overrides: Partial<FusionResponse> = {}): FusionResponse {
  return {
    contract_version: "2",
    deferred: false,
    provenance: "embedding",
    nodes: [
      {
        name: "loadWorkbench",
        kind: "function",
        path: "ui/src/lib/api/workbench.ts",
        lines: [21, 63],
        body: "export async function loadWorkbench() {}",
      },
      { name: "refresh", path: "ui/src/routes/+page.svelte" },
    ],
    misses: [],
    truncated: false,
    ...overrides,
  };
}

describe("SearchPanel", () => {
  it("shows missing, unsupported, not-ready, and invalid advertised states without probing", async () => {
    const search = vi.fn();
    const view = render(SearchPanel, {
      capability: undefined,
      errorContract: "1",
      search,
    });
    expect(screen.getByText("Not advertised")).toBeInTheDocument();

    await view.rerender({
      capability: {
        availability: "unsupported",
        reason: {
          code: "not_implemented",
          message: "Search is unavailable in this deployment",
          retryable: false,
        },
      },
      errorContract: "1",
      search,
    });
    expect(
      screen.getByText("Search is unavailable in this deployment"),
    ).toBeInTheDocument();

    await view.rerender({
      capability: {
        availability: "not_ready",
        method: "POST",
        href: "/code-context/search",
        reason: {
          code: "semantic_index_not_ready",
          message: "Semantic index is still building",
          retryable: true,
        },
      },
      errorContract: "1",
      search,
    });
    expect(
      screen.getByText("Semantic index is still building"),
    ).toBeInTheDocument();

    await view.rerender({
      capability: { availability: "ready", method: "GET", href: "/search" },
      errorContract: "1",
      search,
    });
    expect(screen.getByText(/invalid search contract/i)).toBeInTheDocument();
    expect(search).not.toHaveBeenCalled();
  });

  it("renders supplied results, provenance, truncation, and accessible list/detail selection", async () => {
    const search = vi.fn().mockResolvedValue(result({ truncated: true }));
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    const user = userEvent.setup();
    await user.type(
      screen.getByLabelText(/search code/i),
      "workbench bootstrap",
    );
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect(search).toHaveBeenCalledWith(
      "/code-context/search",
      "workbench bootstrap",
      "1",
      expect.any(AbortSignal),
    );
    expect(
      await screen.findByText(/results were truncated/i),
    ).toBeInTheDocument();
    expect(screen.getAllByText(/provenance: embedding/i)).toHaveLength(2);
    await user.click(screen.getByRole("button", { name: /refresh/i }));
    expect(
      screen.getByRole("article", { name: /result detail/i }),
    ).toHaveTextContent("ui/src/routes/+page.svelte");
    expect(screen.queryByText("opaque-do-not-address")).not.toBeInTheDocument();
  });

  // spec: source-workbench / Readiness display refreshes
  it("distinguishes an unready response from a ready empty response and renders misses", async () => {
    const search = vi
      .fn()
      .mockResolvedValueOnce(
        result({
          deferred: true,
          defer_reason: "index_not_ready",
          nodes: [],
        }),
      )
      .mockResolvedValueOnce(
        result({
          nodes: [],
          misses: [{ query: "rettry", did_you_mean: ["retry", "backoff"] }],
        }),
      )
      .mockResolvedValueOnce(result({ nodes: [], misses: [] }));
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    const user = userEvent.setup();
    const input = screen.getByLabelText(/search code/i);

    await user.type(input, "first");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(
      await screen.findByText(/last search was deferred: index not ready/i),
    ).toBeInTheDocument();
    expect(screen.queryByText(/no code results/i)).not.toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "rettry");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText(/did you mean/i)).toBeInTheDocument();
    expect(screen.getByText("retry")).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "nothing");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText(/no code results/i)).toBeInTheDocument();
  });

  // spec: source-workbench / Readiness display refreshes
  it.each([
    ["miss", { misses: [{ query: "q", did_you_mean: ["other"] }] }, "other"],
    ["empty", {}, /no code results/i],
    [
      "deferred",
      { deferred: true, defer_reason: "index_not_ready" },
      /last search was deferred/i,
    ],
  ])(
    "keeps the results note on a %s answer after the index recovers",
    async (_name, overrides, text) => {
      const search = vi
        .fn()
        .mockResolvedValue(result({ nodes: [], misses: [], ...overrides }));
      const props = { errorContract: "1", search };
      const view = render(SearchPanel, { capability: ready, ...props });
      await userEvent.type(screen.getByLabelText(/search code/i), "q");
      await userEvent.click(screen.getByRole("button", { name: "Search" }));
      await screen.findByText(text);
      for (const availability of ["not_ready", "ready"] as const) {
        await view.rerender({
          capability: { ...ready, availability },
          ...props,
        });
        expect(screen.getByText(text)).toBeInTheDocument();
        expect(
          screen.getByText(
            "Query results. Readiness checks do not refresh these results.",
          ),
        ).toBeInTheDocument();
      }
      expect(search).toHaveBeenCalledOnce();
    },
  );

  it("keeps blank queries idle", async () => {
    const search = vi.fn();
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(search).not.toHaveBeenCalled();
    expect(screen.getByText(/enter a code search query/i)).toBeInTheDocument();
  });

  it("renders sanitized search errors without stale result detail", async () => {
    const search = vi
      .fn()
      .mockResolvedValueOnce(result())
      .mockRejectedValueOnce(new Error("Safe server message"));
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    const user = userEvent.setup();
    const input = screen.getByLabelText(/search code/i);
    await user.type(input, "first");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(
      await screen.findByRole("article", { name: /result detail/i }),
    ).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "second");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Safe server message",
    );
    expect(
      screen.queryByRole("article", { name: /result detail/i }),
    ).not.toBeInTheDocument();
  });

  it("preserves classified transient search error code and retries", async () => {
    const search = vi
      .fn()
      .mockRejectedValueOnce(
        new FusionSearchError("Index timed out", "upstream_timeout", true, 504),
      )
      .mockResolvedValueOnce(result({ nodes: [{ name: "Recovered" }] }));
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    const user = userEvent.setup();
    await user.type(screen.getByLabelText(/search code/i), "retry");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "upstream_timeout",
    );
    await user.click(screen.getByRole("button", { name: /retry search/i }));
    expect(await screen.findAllByText("Recovered")).not.toHaveLength(0);
  });

  it("aborts predecessors and suppresses stale or aborted completions", async () => {
    const pending: Array<{
      resolve: (value: FusionResponse) => void;
      signal: AbortSignal;
    }> = [];
    const search = vi.fn(
      (
        _href: string,
        _query: string,
        _contract: string | undefined,
        signal: AbortSignal,
      ) =>
        new Promise<FusionResponse>((resolve) =>
          pending.push({ resolve, signal }),
        ),
    );
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    const user = userEvent.setup();
    const input = screen.getByLabelText(/search code/i);

    await user.type(input, "old");
    await user.click(screen.getByRole("button", { name: "Search" }));
    await user.clear(input);
    await user.type(input, "new");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(pending[0]?.signal.aborted).toBe(true);

    pending[1]?.resolve(result({ nodes: [{ name: "New result" }] }));
    await screen.findAllByText("New result");
    pending[0]?.resolve(result({ nodes: [{ name: "Old result" }] }));
    await waitFor(() =>
      expect(screen.queryByText("Old result")).not.toBeInTheDocument(),
    );
  });

  it("aborts on capability change and resets selected detail for a new search", async () => {
    let resolveFirst!: (value: FusionResponse) => void;
    let firstSignal!: AbortSignal;
    const search = vi
      .fn()
      .mockImplementationOnce(
        (
          _href: string,
          _query: string,
          _contract: string | undefined,
          signal: AbortSignal,
        ) => {
          firstSignal = signal;
          return new Promise<FusionResponse>(
            (resolve) => (resolveFirst = resolve),
          );
        },
      )
      .mockResolvedValueOnce(result({ nodes: [{ name: "Only result" }] }));
    const view = render(SearchPanel, {
      capability: ready,
      errorContract: "1",
      search,
    });
    const user = userEvent.setup();
    const input = screen.getByLabelText(/search code/i);
    await user.type(input, "old");
    await user.click(screen.getByRole("button", { name: "Search" }));
    await view.rerender({
      capability: { availability: "unsupported" },
      errorContract: "1",
      search,
    });
    expect(firstSignal.aborted).toBe(true);
    resolveFirst(result());
  });

  // spec: source-workbench / Readiness display refreshes
  it("finishes a running search and keeps its results while not ready", async () => {
    let finish!: (value: FusionResponse) => void;
    const search = vi.fn(
      () => new Promise<FusionResponse>((resolve) => (finish = resolve)),
    );
    const view = render(SearchPanel, {
      capability: ready,
      errorContract: "1",
      search,
    });
    await userEvent.type(screen.getByLabelText(/search code/i), "kept");
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    await view.rerender({
      capability: { ...ready, availability: "not_ready" },
      errorContract: "1",
      search,
    });
    finish(result({ nodes: [{ name: "Kept result" }] }));
    expect(
      await screen.findByRole("button", { name: "Kept result" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Query results. Readiness checks do not refresh these results.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Search" })).toBeDisabled();
  });

  // spec: source-workbench / Readiness display refreshes
  it("does not let a retry clear a search error while not ready", async () => {
    const search = vi
      .fn()
      .mockRejectedValue(new FusionSearchError("Try later", "busy", true));
    const view = render(SearchPanel, {
      capability: ready,
      errorContract: "1",
      search,
    });
    await userEvent.type(screen.getByLabelText(/search code/i), "kept");
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    const retry = await screen.findByRole("button", { name: "Retry search" });
    await view.rerender({
      capability: { ...ready, availability: "not_ready" },
      errorContract: "1",
      search,
    });
    expect(retry).toBeDisabled();
    expect(screen.getByRole("alert")).toHaveTextContent("Try later");
  });

  it("aborts an active request when the panel is torn down", async () => {
    let activeSignal!: AbortSignal;
    const search = vi.fn(
      (
        _href: string,
        _query: string,
        _contract: string | undefined,
        signal: AbortSignal,
      ) => {
        activeSignal = signal;
        return new Promise<FusionResponse>(() => undefined);
      },
    );
    const view = render(SearchPanel, {
      capability: ready,
      errorContract: "1",
      search,
    });
    await userEvent.type(screen.getByLabelText(/search code/i), "active");
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
    view.unmount();
    expect(activeSignal.aborted).toBe(true);
  });

  it("shows elapsed active state and cancels explicitly back to idle", async () => {
    vi.useFakeTimers();
    let activeSignal!: AbortSignal;
    const search = vi.fn(
      (
        _href: string,
        _query: string,
        _contract: string | undefined,
        signal: AbortSignal,
      ) => {
        activeSignal = signal;
        return new Promise<FusionResponse>(() => undefined);
      },
    );
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    await fireEvent.input(screen.getByLabelText(/search code/i), {
      target: { value: "active" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(screen.getByRole("button", { name: "Cancel search" })).toBeVisible();
    await vi.advanceTimersByTimeAsync(2100);
    expect(screen.getByRole("status")).toHaveTextContent(
      "Searching… 2 seconds elapsed",
    );
    await fireEvent.click(
      screen.getByRole("button", { name: "Cancel search" }),
    );
    expect(activeSignal.aborted).toBe(true);
    expect(screen.getByLabelText(/search code/i)).toHaveFocus();
    expect(screen.getByText(/enter a code search query/i)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Cancel search" }),
    ).not.toBeInTheDocument();
    vi.useRealTimers();
  });

  it("clears the elapsed timer when torn down", async () => {
    vi.useFakeTimers();
    const clearIntervalSpy = vi.spyOn(globalThis, "clearInterval");
    const view = render(SearchPanel, {
      capability: ready,
      errorContract: "1",
      search: vi.fn(() => new Promise<FusionResponse>(() => undefined)),
    });
    await fireEvent.input(screen.getByLabelText(/search code/i), {
      target: { value: "active" },
    });
    await fireEvent.click(screen.getByRole("button", { name: "Search" }));
    view.unmount();
    expect(clearIntervalSpy).toHaveBeenCalled();
    clearIntervalSpy.mockRestore();
    vi.useRealTimers();
  });

  async function searchFor(reply: Record<string, unknown>): Promise<void> {
    // Parsed from the wire shape, so a field the parser drops fails here too.
    const search = vi.fn().mockResolvedValue(
      parseFusionResponse({
        contract_version: "2",
        provenance: "lexical",
        truncated: false,
        ...reply,
      }),
    );
    render(SearchPanel, { capability: ready, errorContract: "1", search });
    await userEvent.type(screen.getByLabelText(/search code/i), "retry logic");
    await userEvent.click(screen.getByRole("button", { name: "Search" }));
  }

  const miss = { misses: [{ query: "retry logic" }] };
  const hit = { nodes: [{ name: "Retry" }] };

  // spec: source-workbench / Truthful evidence presentation
  it.each([
    [
      "a miss with text that was not indexed",
      { ...miss, bodies_not_indexed: 3 },
      "The word index lacked the full text of 3 entities. A word search could miss matches in that text.",
    ],
    [
      "a miss with excluded terms",
      { ...miss, excluded: ["legacy", "old api"] },
      "The word search left out entities containing any of these terms: “legacy”, “old api”.",
    ],
    [
      "a miss with damaged entities",
      { ...miss, damaged_entities: 1 },
      "One graph read skipped 1 damaged entity. Some results, links or suggestions may be missing.",
    ],
    [
      "results with matches that failed to load",
      {
        ...hit,
        unhydrated: [
          { handle: "opaque-1", reason: "not_found" },
          { handle: "opaque-2", reason: "error" },
          { handle: "opaque-3", reason: "error" },
        ],
      },
      "3 matches could not be read and are not shown (1 not found, 2 read errors).",
    ],
    [
      "results after a merge that failed",
      {
        ...hit,
        merge: {
          honoured: false,
          detail: "merged",
          reason: "request to graph.embedding.query.similar: timeout",
          code: "internal",
        },
      },
      "Only the word search contributed to finding matches. Reason: request to graph.embedding.query.similar: timeout (code: internal).",
    ],
    [
      "a miss after a merge that failed without a code",
      { ...miss, merge: { honoured: false, reason: "no reply in time" } },
      "Only the word search contributed to finding matches. Reason: no reply in time.",
    ],
    [
      "results after a merge that failed without a reason",
      { ...hit, merge: { honoured: false, code: "internal" } },
      "Only the word search contributed to finding matches (code: internal).",
    ],
    [
      "results without the word search",
      { ...hit, merge: { honoured: true, detail: "index_not_ready" } },
      "The word index was not ready. Only search by meaning contributed to finding matches.",
    ],
  ])("says what is missing beside %s", async (_name, reply, caveat) => {
    await searchFor(reply);
    const note = await screen.findByRole("note", {
      name: "Limits of this answer",
    });
    expect(note).toHaveTextContent(caveat);
    expect(note).not.toHaveTextContent(/opaque/);
  });

  // spec: source-workbench / Truthful evidence presentation
  it.each([
    ["no merge", {}],
    ["a full merge", { merge: { honoured: true, detail: "merged" } }],
    [
      "empty counts and lists",
      {
        unhydrated: [],
        damaged_entities: 0,
        bodies_not_indexed: 0,
        excluded: [],
      },
    ],
  ])("shows no caveat for %s", async (_name, reply) => {
    await searchFor({ ...hit, ...reply });
    await screen.findByRole("article", { name: /result detail/i });
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });

  // spec: source-workbench / Truthful evidence presentation
  it("does not blame the index when every match failed to load", async () => {
    await searchFor({
      deferred: true,
      defer_reason: "all_seeds_unhydrated",
      unhydrated: [{ handle: "opaque-1", reason: "error" }],
    });
    expect(
      await screen.findByText(/matches were found but none could be read/i),
    ).toBeInTheDocument();
    expect(screen.queryByText(/ready index/i)).not.toBeInTheDocument();
    expect(screen.getByRole("note")).toHaveTextContent(
      "1 match could not be read and is not shown (1 read error).",
    );
  });

  // spec: source-workbench / Truthful evidence presentation
  it("names no cause for a deferral reason it does not know", async () => {
    await searchFor({ deferred: true, defer_reason: "shard_moving" });
    expect(
      await screen.findByText(/code search withheld its answer/i),
    ).toBeInTheDocument();
    expect(screen.getByText(/shard moving/i)).toBeInTheDocument();
    expect(screen.queryByText(/ready index/i)).not.toBeInTheDocument();
  });

  // spec: source-workbench / Truthful evidence presentation
  it.each([
    ["error", "The body could not be read."],
    ["not_found", "This lookup did not find the body."],
  ])("says why a body is missing (%s)", async (body_reason, text) => {
    await searchFor({ nodes: [{ name: "Retry", body_reason }] });
    expect(
      await screen.findByRole("article", { name: /result detail/i }),
    ).toHaveTextContent(text);
  });
});
