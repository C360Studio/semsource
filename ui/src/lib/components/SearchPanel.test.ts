import { fireEvent, render, screen, within } from "@testing-library/svelte";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AgentToolError,
  listReadTools,
  READ_TOOLS,
  type ReadTool,
  type RunTool,
  type ToolDefinition,
  type ToolReply,
} from "$lib/api/agentTools";
import type { Capability } from "$lib/contracts/capabilities";
import {
  exchange,
  replyFullIds,
  replyText,
  toolList,
  type ExchangeName,
} from "../../tests/fixtures/mcp";
import SearchPanel from "./SearchPanel.svelte";

const ready: Capability = {
  availability: "ready",
  method: "POST",
  href: "/mcp-gateway/mcp",
};
const resultNote =
  "Query results. Readiness checks do not refresh these results.";

const list = () =>
  Promise.resolve(
    READ_TOOLS.map(
      (name) => toolList().find((tool) => tool.name === name) as ToolDefinition,
    ),
  );
const replying = (reply: unknown) =>
  vi.fn<RunTool>().mockResolvedValue({
    text: typeof reply === "string" ? reply : JSON.stringify(reply),
    isError: false,
  });

async function open(run: RunTool, props: Record<string, unknown> = {}) {
  const view = render(SearchPanel, { capability: ready, list, run, ...props });
  await screen.findByLabelText("Tool");
  return view;
}
const input = (name: string) => screen.getByLabelText(new RegExp(`^${name}`));
const choose = (tool: ReadTool) =>
  userEvent.selectOptions(screen.getByLabelText("Tool"), tool);
const submit = () =>
  userEvent.click(screen.getByRole("button", { name: "Run tool" }));
async function ask(run: RunTool, props?: Record<string, unknown>) {
  const view = await open(run, props);
  await userEvent.type(input("query"), "retry logic");
  await submit();
  return view;
}
const reply = () => screen.findByRole("article", { name: "Tool reply" });

/** Every field name and value of a reply, in its own order. */
function leaves(value: unknown): string[] {
  if (Array.isArray(value))
    return value.length ? value.flatMap(leaves) : ["[]"];
  if (typeof value === "object" && value !== null)
    return Object.entries(value).flatMap(([name, item]) => [
      name,
      ...leaves(item),
    ]);
  return [value === "" ? '""' : String(value)];
}

afterEach(() => vi.useRealTimers());

describe("SearchPanel", () => {
  // spec: source-workbench / The capability document names the agent tool endpoint
  it("says why no tool can be run and sends nothing", async () => {
    const listed = vi.fn(list);
    const run = vi.fn<RunTool>();
    const view = render(SearchPanel, {
      capability: undefined,
      list: listed,
      run,
    });
    expect(screen.getByText("Not advertised")).toBeInTheDocument();
    await view.rerender({
      capability: {
        availability: "unsupported",
        reason: { code: "x", message: "No tools here", retryable: false },
      },
    });
    expect(screen.getByText("No tools here")).toBeInTheDocument();
    await view.rerender({
      capability: { ...ready, href: "https://other.example/mcp" },
    });
    expect(
      screen.getByText(/invalid agent tools contract/i),
    ).toBeInTheDocument();
    expect(listed).not.toHaveBeenCalled();
    expect(run).not.toHaveBeenCalled();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("offers only the six read tools of the server's list", async () => {
    const fetcher = vi.fn<typeof fetch>(async (_url, init) => {
      const body = String(init?.body ?? "");
      if (init?.method === "DELETE") return exchange("delete");
      if (body.includes('"initialize"')) return exchange("initialize");
      if (body.includes("notifications/")) return exchange("initialized");
      return exchange("tools_list");
    });
    await open(vi.fn<RunTool>(), {
      list: (href: string, signal: AbortSignal) =>
        listReadTools(fetcher, href, signal),
    });
    expect(
      within(screen.getByLabelText("Tool"))
        .getAllByRole("option")
        .map((option) => option.textContent),
    ).toEqual([
      "code_search",
      "code_context",
      "doc_context",
      "code_impact",
      "graph_search",
      "code_changes",
    ]);
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it.each<[ReadTool, Record<string, string>, Record<string, unknown>]>([
    [
      "code_search",
      { query: "retry", limit: "51", bodies: "false" },
      { query: "retry", limit: 51, bodies: false },
    ],
    [
      "code_context",
      { query: "Start", repository: "svc" },
      { query: "Start", repository: "svc" },
    ],
    [
      "doc_context",
      { query: "setup", bodies: "true" },
      { query: "setup", bodies: true },
    ],
    [
      "code_impact",
      { query: "Start", offset: "0", limit: "x" },
      { query: "Start", offset: 0, limit: "x" },
    ],
    ["graph_search", { query: "how" }, { query: "how" }],
    ["graph_search", { dependencies_of: "h2" }, { dependencies_of: "h2" }],
    [
      "code_changes",
      { project: "svc", from: "1.0.0", to: "1.1.0" },
      { project: "svc", from: "1.0.0", to: "1.1.0" },
    ],
  ])(
    "runs %s with exactly the arguments entered",
    async (tool, typed, sent) => {
      const run = vi
        .fn<RunTool>()
        .mockResolvedValue({ text: replyText(tool), isError: false });
      await open(run);
      await choose(tool);
      for (const [name, value] of Object.entries(typed))
        if (input(name).tagName === "SELECT")
          await userEvent.selectOptions(input(name), value);
        else await userEvent.type(input(name), value);
      await submit();
      expect(run).toHaveBeenCalledExactlyOnceWith(
        "/mcp-gateway/mcp",
        tool,
        sent,
        expect.any(AbortSignal),
      );
      expect(await reply()).toHaveTextContent(
        `${tool} Arguments sent: ${JSON.stringify(sent)}`,
      );
    },
  );

  // spec: source-workbench / The search panel runs the agent read tools
  it("does not run a tool whose required argument is blank", async () => {
    const run = vi.fn<RunTool>();
    await open(run);
    await submit();
    await userEvent.type(input("query"), "   ");
    await submit();
    expect(run).not.toHaveBeenCalled();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("says so when a tool has an argument it cannot offer", async () => {
    await open(vi.fn<RunTool>(), {
      list: async () => [
        {
          name: "code_search",
          description: "",
          inputSchema: { properties: { scope: { type: ["null", "array"] } } },
        },
      ],
    });
    expect(screen.getByRole("alert")).toHaveTextContent(
      "no input for the argument scope (array)",
    );
    expect(screen.getByRole("button", { name: "Run tool" })).toBeDisabled();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("shows a tool's own error as an agent gets it", async () => {
    await ask(
      vi.fn<RunTool>().mockResolvedValue({
        text: replyText("refused_argument"),
        isError: true,
      }),
    );
    expect(await reply()).toHaveTextContent(
      "limit must be an integer between 1 and 50",
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "code_search returned an error",
    );
  });

  // spec: source-workbench / A tool reply is shown whole
  it.each<ExchangeName>([...READ_TOOLS])(
    "shows every field and value of the recorded %s reply, in order",
    async (tool) => {
      const text = replyText(tool);
      await ask(vi.fn<RunTool>().mockResolvedValue({ text, isError: false }));
      const shown = (await reply()).textContent ?? "";
      let at = shown.indexOf("Arguments sent");
      for (const leaf of leaves(JSON.parse(text))) {
        const found = shown.indexOf(leaf, at);
        expect(found, `${leaf} after position ${at}`).toBeGreaterThan(-1);
        at = found + leaf.length;
      }
      expect(at).toBeLessThanOrEqual(shown.indexOf("Exact reply text"));
      expect(screen.getByTestId("exact-reply").textContent).toBe(text);
    },
  );

  // spec: source-workbench / A tool reply is shown whole
  it("shows a field it has never seen, and empty and null values", async () => {
    await ask(
      replying({
        future_field: { nested: [true, null, "", [], {}] },
        count: 0,
        missing: null,
        blank: "",
      }),
    );
    expect(
      (await reply()).querySelector("dl")?.textContent?.replace(/\s+/g, ""),
    ).toBe('future_fieldnestedtruenull""[]{}count0missingnullblank""');
  });

  // spec: source-workbench / A tool reply is shown whole
  it("shows markup in a body as text", async () => {
    await ask(
      replying({
        nodes: [{ body: "<script>window.pwned = 1</script>\n<img src=x>" }],
      }),
    );
    const article = await reply();
    expect(article).toHaveTextContent("<script>window.pwned = 1</script>");
    expect(article.querySelector("script, img")).toBeNull();
  });

  // spec: source-workbench / A tool reply is shown whole
  it("shows a reply that is not JSON unchanged", async () => {
    await ask(replying("plain  words\nsecond line"));
    expect((await reply()).querySelector(".plain")?.textContent).toBe(
      "plain  words\nsecond line",
    );
  });

  const limits: [string, Record<string, unknown>, string][] = [
    [
      "text that was not indexed",
      { bodies_not_indexed: 3 },
      "The word index lacked the full text of 3 entities. A word search could miss matches in that text.",
    ],
    [
      "excluded terms",
      { excluded: ["legacy", "old api"] },
      "The word search left out entities containing any of these terms: “legacy”, “old api”.",
    ],
    [
      "damaged entities",
      { damaged_entities: 1 },
      "One graph read skipped 1 damaged entity. Some results, links or suggestions may be missing.",
    ],
    [
      "matches that failed to load",
      {
        unhydrated: [
          { handle: "opaque-1", reason: "not_found" },
          { handle: "opaque-2", reason: "error" },
          { handle: "opaque-3", reason: "error" },
        ],
      },
      "3 matches could not be read and are not shown (1 not found, 2 read errors).",
    ],
    [
      "a merge that failed",
      { merge: { honoured: false, reason: "timeout", code: "internal" } },
      "Only the word search contributed to finding matches. Reason: timeout (code: internal).",
    ],
    [
      "a merge without the word search",
      { merge: { honoured: true, detail: "index_not_ready" } },
      "The word index was not ready. Only search by meaning contributed to finding matches.",
    ],
    [
      "a truncated reply",
      { truncated: true },
      "The server truncated this reply; what it lists is not complete.",
    ],
    [
      "a deferral for an index",
      { deferred: true, defer_reason: "index_not_ready" },
      "The answer was deferred: an index had not reported ready, so this reply is not an empty result.",
    ],
    [
      "a deferral it does not know",
      { deferred: true, defer_reason: "shard_moving" },
      "The answer was withheld, so this reply is not an empty result.",
    ],
    [
      "a limit beside one it cannot read",
      { excluded: 7, damaged_entities: 2 },
      "One graph read skipped 2 damaged entities. Some results, links or suggestions may be missing.",
    ],
  ];
  // spec: source-workbench / Truthful evidence presentation
  it.each(limits)(
    "explains %s beside the reply",
    async (_name, fields, text) => {
      await ask(replying({ truncated: false, ...fields }));
      const note = await screen.findByRole("note", {
        name: "Limits of this answer",
      });
      expect(
        within(note)
          .getAllByRole("listitem")
          .map((item) => item.textContent),
      ).toEqual([text]);
    },
  );

  const nested: [
    string,
    Record<string, unknown>,
    Record<string, unknown>,
    string,
  ][] = [
    [
      "relationships left out of a listed result",
      { nodes: [{ name: "A" }, { name: "B", relations_truncated: true }] },
      { nodes: [{ name: "A" }, { name: "B", relations_truncated: false }] },
      "Some relationships of a listed result are not shown.",
    ],
    [
      "impact counts that stopped early",
      { impact: { nodes: 200, files: 50, truncated: true } },
      { impact: { nodes: 200, files: 50, truncated: false } },
      "The impact counts are lower bounds: more symbols and files may be affected.",
    ],
    [
      "dependents on another page",
      { dependents: { Start: { total: 30, offset: 0, next_offset: 25 } } },
      { dependents: { Start: { total: 30, offset: 25 } } },
      "More dependents are on another page: run the tool again with offset set to next_offset.",
    ],
    [
      "mentions that could not be checked",
      { unlinked_mentions: { "a.md#1": { mentions: [], complete: false } } },
      { unlinked_mentions: { "a.md#1": { mentions: [], complete: true } } },
      "Some mentions in a listed passage could not be checked, so they are neither linked nor listed as unlinked.",
    ],
    [
      "a path walk that left entities out",
      { path: { entities: [], edges: [], truncated: true } },
      { path: { entities: [], edges: [], truncated: false } },
      "The path walk left out some entities it found.",
    ],
  ];
  // spec: source-workbench / Truthful evidence presentation
  it.each(nested)(
    "explains %s though the reply itself is not truncated",
    async (_name, limited, whole, text) => {
      const view = await ask(replying({ truncated: false, ...limited }));
      const note = await screen.findByRole("note", {
        name: "Limits of this answer",
      });
      expect(
        within(note)
          .getAllByRole("listitem")
          .map((item) => item.textContent),
      ).toEqual([text]);
      view.unmount();

      await ask(replying({ truncated: false, ...whole }));
      await reply();
      expect(screen.queryByRole("note")).not.toBeInTheDocument();
    },
  );

  // spec: source-workbench / Truthful evidence presentation
  it("does not blame the index when every match failed to load", async () => {
    await ask(
      replying({
        deferred: true,
        defer_reason: "all_seeds_unhydrated",
        unhydrated: [{ handle: "opaque-1", reason: "error" }],
      }),
    );
    const note = await screen.findByRole("note");
    expect(note).toHaveTextContent("matches were found but none could be read");
    expect(note).toHaveTextContent(
      "1 match could not be read and is not shown (1 read error).",
    );
    expect(note).not.toHaveTextContent(/index/);
  });

  // spec: source-workbench / Truthful evidence presentation
  it("explains skipped and unreadable bodies of a comparison that lists every change", async () => {
    await ask(
      vi
        .fn<RunTool>()
        .mockResolvedValue({ text: replyText("code_changes"), isError: false }),
    );
    expect(
      within(await screen.findByRole("note"))
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual(["2 bodies were skipped for size.", "1 body could not be read."]);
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
        omitted_bodies: 0,
        failed_bodies: 0,
      },
    ],
  ])("adds no caveat for %s", async (_name, fields) => {
    await ask(replying({ truncated: false, ...fields }));
    await reply();
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });

  // spec: source-workbench / Truthful evidence presentation
  it.each([
    ["error", "The body could not be read."],
    ["not_found", "This lookup did not find the body."],
  ])("says why a body is missing (%s)", async (body_reason, text) => {
    await ask(replying({ nodes: [{ name: "Retry", body_reason }] }));
    const value = within(await reply())
      .getByText("body_reason")
      .closest("div");
    expect(value).toHaveTextContent(`body_reason ${body_reason}`);
    expect(value).toHaveTextContent(text);
  });

  const semantic = {
    label: "Semantic index",
    state: "building",
    reason: "The required readiness dependency is not ready",
  };
  const structural = {
    label: "Structural index",
    state: "reset_required",
    reason: "Rebuild the index",
  };
  // spec: source-workbench / Readiness display refreshes
  it.each([
    ["one index", [semantic]],
    ["two indexes", [structural, semantic]],
  ])(
    "names %s that lags, with its reason, and still runs",
    async (_name, indexes) => {
      const run = replying({ nodes: [] });
      await ask(run, { indexes });
      for (const { label, state, reason } of indexes)
        expect(
          screen.getByText(
            `${label}: ${state.replaceAll("_", " ")} — ${reason}`,
          ),
        ).toBeInTheDocument();
      await reply();
      expect(run).toHaveBeenCalledOnce();
    },
  );

  // spec: source-workbench / Readiness display refreshes
  it("keeps the form, the reply and its label through readiness checks", async () => {
    const run = replying({ nodes: [{ name: "Kept result" }] });
    const view = await ask(run);
    await reply();
    for (const indexes of [[semantic], []]) {
      await view.rerender({ capability: { ...ready }, indexes });
      expect(screen.getByText("Kept result")).toBeInTheDocument();
      expect(screen.getByText(resultNote)).toBeInTheDocument();
      expect(input("query")).toHaveValue("retry logic");
    }
    expect(run).toHaveBeenCalledOnce();
  });

  // spec: source-workbench / Readiness display refreshes
  it("drops the reply when the advertised route changes", async () => {
    const view = await ask(replying({ nodes: [] }));
    await reply();
    await view.rerender({ capability: { ...ready, href: "/other/mcp" } });
    expect(
      screen.queryByRole("article", { name: "Tool reply" }),
    ).not.toBeInTheDocument();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("replaces a reply with the next run's failure and can retry it", async () => {
    const run = vi
      .fn<RunTool>()
      .mockResolvedValueOnce({ text: "{}", isError: false })
      .mockRejectedValueOnce(new AgentToolError("Could not reach it", true))
      .mockResolvedValueOnce({ text: '{"name":"Recovered"}', isError: false });
    await ask(run);
    await reply();
    await submit();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Could not reach it",
    );
    expect(
      screen.queryByRole("article", { name: "Tool reply" }),
    ).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Retry run" }));
    expect(await reply()).toHaveTextContent("Recovered");
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("says when the tool list cannot be loaded, and loads it on retry", async () => {
    const listed = vi
      .fn(list)
      .mockRejectedValueOnce(new AgentToolError("No answer", true));
    render(SearchPanel, {
      capability: ready,
      list: listed,
      run: vi.fn<RunTool>(),
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("No answer");
    await userEvent.click(
      screen.getByRole("button", { name: "Retry tool list" }),
    );
    expect(await screen.findByLabelText("Tool")).toBeInTheDocument();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("stops a run on cancel and shows nothing for it", async () => {
    let finish!: (value: ToolReply) => void;
    let signal!: AbortSignal;
    await open((_href, _tool, _args, given) => {
      signal = given;
      return new Promise((resolve) => (finish = resolve));
    });
    vi.useFakeTimers();
    await fireEvent.input(input("query"), { target: { value: "slow" } });
    await fireEvent.click(screen.getByRole("button", { name: "Run tool" }));
    await vi.advanceTimersByTimeAsync(2100);
    expect(screen.getByRole("status")).toHaveTextContent(
      "Running… 2 seconds elapsed",
    );
    await fireEvent.click(screen.getByRole("button", { name: "Cancel run" }));
    expect(signal.aborted).toBe(true);
    expect(screen.getByLabelText("Tool")).toHaveFocus();
    finish({ text: '{"name":"Late"}', isError: false });
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.queryByText("Late")).not.toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("drops a pending run and its late failure when the tool changes", async () => {
    let fail!: (cause: Error) => void;
    let signal!: AbortSignal;
    await ask((_href, _tool, _args, given) => {
      signal = given;
      return new Promise((_resolve, reject) => (fail = reject));
    });
    await choose("graph_search");
    expect(signal.aborted).toBe(true);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    fail(new AgentToolError("Could not reach it", true));
    await new Promise((resolve) => setTimeout(resolve));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("drops a failed run's retry, but not a reply, when the tool changes", async () => {
    const run = vi
      .fn<RunTool>()
      .mockRejectedValueOnce(new AgentToolError("Could not reach it", true))
      .mockResolvedValueOnce({ text: '{"name":"Kept"}', isError: false });
    await ask(run);
    await screen.findByRole("button", { name: "Retry run" });
    await choose("graph_search");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    await submit();
    expect(await reply()).toHaveTextContent("graph_search");
    await choose("code_search");
    expect(await reply()).toHaveTextContent("Kept");
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("shows only the latest run, and aborts it when the panel goes away", async () => {
    const pending: {
      resolve: (value: ToolReply) => void;
      signal: AbortSignal;
    }[] = [];
    const view = await ask(
      (_href, _tool, _args, signal) =>
        new Promise((resolve) => pending.push({ resolve, signal })),
    );
    await submit();
    expect(pending[0].signal.aborted).toBe(true);
    pending[0].resolve({ text: '{"name":"Old"}', isError: false });
    await Promise.resolve();
    expect(screen.queryByText("Old")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Running");
    view.unmount();
    expect(pending[1].signal.aborted).toBe(true);
  });

  const acme = (repository: string, tail: string) =>
    `acme.semsource-1a2b3c.${repository}.${tail}`;
  const start = "golang.function.main-go-Start";
  const both = { graph_projection: {}, doc_context: {} };
  const opens = () =>
    screen.queryAllByRole("button", { name: /^Open in graph/ });

  // spec: source-workbench / A result opens in the graph view
  it("opens the entity of the result's own repository", async () => {
    const onOpen = vi.fn();
    const run = vi.fn<RunTool>().mockResolvedValue({
      text: JSON.stringify({
        nodes: [
          { handle: start, repository: "a" },
          { handle: start, repository: "b" },
        ],
      }),
      isError: false,
      fullIds: {
        a: { [start]: acme("a", start) },
        b: { [start]: acme("b", start) },
      },
    });
    await ask(run, { routes: both, onOpen });
    await reply();
    expect(opens()).toHaveLength(2);
    for (const repository of ["b", "a"])
      await userEvent.click(
        screen.getByRole("button", {
          name: `Open in graph: ${start} in ${repository}`,
        }),
      );
    expect(onOpen.mock.calls).toEqual([[acme("b", start)], [acme("a", start)]]);
  });

  // spec: source-workbench / A result opens in the graph view
  it.each<[ReadTool, string[]]>([
    [
      "code_search",
      ["Start", "Stop"].map((n) =>
        acme("github-com-acme-svc", `golang.function.main-go-${n}`),
      ),
    ],
    [
      "code_impact",
      ["main", "Start"].map((n) =>
        acme("github-com-acme-svc", `golang.function.main-go-${n}`),
      ),
    ],
    [
      "doc_context",
      [acme("github-com-acme-svc", "web.chunk.docs_2fguide_2emd_230012")],
    ],
    ["code_changes", ["1-0-0", "1-1-0"].map((v) => acme(`svc-${v}`, start))],
  ])("opens every entity of the recorded %s reply", async (tool, ids) => {
    const onOpen = vi.fn();
    await ask(
      vi.fn<RunTool>().mockResolvedValue({
        text: replyText(tool),
        isError: false,
        fullIds: replyFullIds(tool),
      }),
      { routes: both, onOpen },
    );
    await reply();
    for (const button of opens()) await userEvent.click(button);
    expect(onOpen.mock.calls.map(([id]) => id as string)).toEqual(ids);
  });

  // spec: source-workbench / A result opens in the graph view
  it("offers nothing for a commit, a folder, or a short ID without its full one", async () => {
    await ask(
      replying({
        matches: [
          { id: acme("a", "git.commit.abc") },
          { id: acme("a", "code.folder.ctl") },
          { id: acme("a", start) },
        ],
        nodes: [{ handle: start, repository: "a" }],
      }),
      { routes: both },
    );
    expect(await reply()).toHaveTextContent(acme("a", "git.commit.abc"));
    expect(opens().map((button) => button.getAttribute("aria-label"))).toEqual([
      `Open in graph: ${acme("a", start)}`,
    ]);
  });

  // spec: source-workbench / A result opens in the graph view
  it("disables only the results whose route waits, and says why once", async () => {
    const code = acme("a", start);
    const view = await ask(
      replying({
        matches: [{ id: code }, { id: code }, { id: acme("a", "web.doc.x") }],
      }),
      {
        routes: {
          graph_projection: { waiting: "Still building" },
          doc_context: {},
        },
      },
    );
    await reply();
    expect(
      opens().map((button) => (button as HTMLButtonElement).disabled),
    ).toEqual([true, true, false]);
    expect(screen.getAllByText(/Still building/)).toHaveLength(1);
    expect(screen.getByText(/Still building/)).toHaveTextContent(
      "Code results cannot be opened in the graph yet: Still building",
    );
    await view.rerender({ routes: both });
    expect(opens()[0]).toBeEnabled();
    expect(screen.queryByText(/Still building/)).not.toBeInTheDocument();
    await view.rerender({ routes: {} });
    expect(opens()).toHaveLength(0);
  });
});
