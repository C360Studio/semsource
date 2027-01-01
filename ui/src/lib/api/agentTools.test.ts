import { describe, expect, it, vi } from "vitest";
import {
  exchange,
  replyFullIds,
  replyText,
  type ExchangeName,
} from "../../tests/fixtures/mcp";
import {
  AgentToolError,
  listReadTools,
  READ_TOOLS,
  runReadTool,
  type ReadTool,
} from "./agentTools";

const href = "/mcp-gateway/mcp";

interface Sent {
  method: string;
  session: string | null;
  message: Record<string, unknown> | null;
}

/** Answers as the recorded endpoint does; `answer` names the exchange of the request itself. */
function endpoint(
  answer: ExchangeName | ((init: RequestInit) => Promise<Response>),
) {
  const sent: Sent[] = [];
  const fetcher = vi.fn<typeof fetch>(async (_url, init = {}) => {
    const message = init.body
      ? (JSON.parse(String(init.body)) as Record<string, unknown>)
      : null;
    sent.push({
      method: init.method ?? "GET",
      session: new Headers(init.headers).get("Mcp-Session-Id"),
      message,
    });
    if (init.method === "DELETE") return exchange("delete");
    if (message?.method === "initialize") return exchange("initialize");
    if (String(message?.method).startsWith("notifications/"))
      return exchange("initialized");
    return typeof answer === "string" ? exchange(answer) : answer(init);
  });
  return { fetcher, sent };
}

const steps = (sent: Sent[]) =>
  sent.map(({ method, message }) => message?.method ?? method);

describe("agent tools client", () => {
  // spec: source-workbench / The search panel runs the agent read tools
  it.each(READ_TOOLS)("runs %s in one session and closes it", async (tool) => {
    const { fetcher, sent } = endpoint(tool);
    const args = { query: "start", limit: 3, bodies: false };
    const reply = await runReadTool(
      fetcher,
      href,
      tool,
      args,
      new AbortController().signal,
    );
    expect(reply).toEqual({
      text: replyText(tool),
      isError: false,
      fullIds: replyFullIds(tool),
    });
    await vi.waitFor(() => expect(sent).toHaveLength(4));
    expect(steps(sent)).toEqual([
      "initialize",
      "notifications/initialized",
      "tools/call",
      "DELETE",
    ]);
    expect(sent[2].message?.params).toEqual({
      name: tool,
      arguments: args,
      _meta: { "semsource/full_ids": true },
    });
    expect(sent.map(({ session }) => session)).toEqual([
      null,
      "session-1",
      "session-1",
      "session-1",
    ]);
    expect(fetcher.mock.calls.every(([url]) => url === href)).toBe(true);
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("returns a tool's error text as the agent gets it", async () => {
    const { fetcher } = endpoint("refused_argument");
    await expect(
      runReadTool(
        fetcher,
        href,
        "code_search",
        { query: "start", limit: 51 },
        new AbortController().signal,
      ),
    ).resolves.toEqual({
      text: "limit must be an integer between 1 and 50",
      isError: true,
      fullIds: undefined,
    });
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it.each(["add_source", "remove_source", "source_status", "constructor"])(
    "refuses %s without sending anything",
    async (tool) => {
      const { fetcher } = endpoint("code_search");
      await expect(
        runReadTool(
          fetcher,
          href,
          tool as ReadTool,
          {},
          new AbortController().signal,
        ),
      ).rejects.toThrow(`does not run ${tool}`);
      expect(fetcher).not.toHaveBeenCalled();
    },
  );

  // spec: source-workbench / The search panel runs the agent read tools
  it("lists only the six read tools, with the server's schemas", async () => {
    const { fetcher } = endpoint("tools_list");
    const tools = await listReadTools(
      fetcher,
      href,
      new AbortController().signal,
    );
    expect(tools.map(({ name }) => name)).toEqual([
      "code_search",
      "code_context",
      "doc_context",
      "code_impact",
      "graph_search",
      "code_changes",
    ]);
    expect(tools[5].inputSchema).toMatchObject({
      required: ["project", "from", "to"],
    });
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it("tells the server to cancel, then closes the session", async () => {
    const controller = new AbortController();
    const { fetcher, sent } = endpoint(
      (init) =>
        new Promise((_resolve, reject) => {
          init.signal?.addEventListener("abort", () =>
            reject(new DOMException("aborted", "AbortError")),
          );
        }),
    );
    const run = runReadTool(
      fetcher,
      href,
      "code_impact",
      { query: "Start" },
      controller.signal,
    );
    await vi.waitFor(() => expect(sent).toHaveLength(3));
    controller.abort();
    await expect(run).rejects.toMatchObject({ name: "AbortError" });
    await vi.waitFor(() => expect(sent).toHaveLength(5));
    expect(steps(sent).slice(3)).toEqual(["notifications/cancelled", "DELETE"]);
    expect(sent[3].message?.params).toEqual({ requestId: sent[2].message?.id });
  });

  // spec: source-workbench / The search panel runs the agent read tools
  it.each<[string, () => Promise<Response>, string, boolean]>([
    [
      "a protocol error",
      async () => exchange("call_without_session"),
      "invalid during session initialization",
      false,
    ],
    ["a lost session", async () => exchange("call_after_delete"), "404", false],
    [
      "a proxy error",
      async () => new Response("bad gateway", { status: 502 }),
      "502",
      true,
    ],
    [
      "a dropped connection",
      async () => {
        throw new TypeError("network");
      },
      "Could not reach",
      true,
    ],
    [
      "a body that is not MCP",
      async () => new Response("<html>", { status: 200 }),
      "unreadable",
      false,
    ],
    [
      "a reply without content",
      async () =>
        Response.json({ jsonrpc: "2.0", id: 2, result: { content: [] } }),
      "unreadable",
      false,
    ],
  ])(
    "reports %s and still closes the session",
    async (_name, answer, text, retryable) => {
      const { fetcher, sent } = endpoint(answer);
      const run = runReadTool(
        fetcher,
        href,
        "code_search",
        { query: "q" },
        new AbortController().signal,
      );
      await expect(run).rejects.toThrow(text);
      await expect(run).rejects.toMatchObject({ retryable });
      await expect(run).rejects.toBeInstanceOf(AgentToolError);
      await vi.waitFor(() => expect(steps(sent).at(-1)).toBe("DELETE"));
    },
  );

  // spec: source-workbench / The search panel runs the agent read tools
  it("sends nothing to another origin", async () => {
    const { fetcher } = endpoint("code_search");
    for (const other of ["https://other.example/mcp", "//other.example/mcp"])
      await expect(
        runReadTool(
          fetcher,
          other,
          "code_search",
          { query: "q" },
          new AbortController().signal,
        ),
      ).rejects.toThrow("advertised route is invalid");
    expect(fetcher).not.toHaveBeenCalled();
  });
});
