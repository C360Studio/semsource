import type { FullIds } from "$lib/contracts/entityRoute";
import { resolveAdvertisedRoute } from "./advertisedRoute";

/** The read tools the workbench may run. The endpoint offers others that change sources. */
export const READ_TOOLS = [
  "code_search",
  "code_context",
  "doc_context",
  "code_impact",
  "graph_search",
  "code_changes",
] as const;
export type ReadTool = (typeof READ_TOOLS)[number];

export interface ToolDefinition {
  name: ReadTool;
  description: string;
  inputSchema: unknown;
}

export interface ToolReply {
  /** The text an agent receives, unchanged. */
  text: string;
  isError: boolean;
  /** Absent from a backend that does not send them. */
  fullIds?: FullIds;
}

export type ListTools = (
  href: string,
  signal: AbortSignal,
) => Promise<ToolDefinition[]>;

export type RunTool = (
  href: string,
  tool: ReadTool,
  args: Record<string, unknown>,
  signal: AbortSignal,
) => Promise<ToolReply>;

export class AgentToolError extends Error {
  constructor(
    message: string,
    readonly retryable: boolean,
  ) {
    super(message);
    this.name = "AgentToolError";
  }
}

// Asks for the full IDs behind a reply's short ones; the text stays an agent's.
const FULL_IDS = "semsource/full_ids";
const PROTOCOL_VERSION = "2025-06-18";
const INITIALIZE_ID = 1;
const REQUEST_ID = 2;

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function unreadable(): AgentToolError {
  return new AgentToolError(
    "SemSource returned an unreadable MCP reply",
    false,
  );
}

/** The JSON-RPC messages in an MCP body: a JSON document or a finished SSE stream. */
function messages(contentType: string, body: string): unknown[] {
  try {
    if (!contentType.startsWith("text/event-stream")) return [JSON.parse(body)];
    return body
      .split(/\r?\n\r?\n/)
      .map((event) =>
        event
          .split(/\r?\n/)
          .filter((line) => line.startsWith("data:"))
          .map((line) => line.slice(5).replace(/^ /, ""))
          .join("\n"),
      )
      .filter((data) => data !== "")
      .map((data) => JSON.parse(data) as unknown);
  } catch {
    throw unreadable();
  }
}

/**
 * Runs one MCP request in a session of its own, closed afterwards, so nothing
 * has to be recovered when the backend restarts.
 */
async function request(
  fetcher: typeof fetch,
  href: string,
  method: string,
  params: Record<string, unknown>,
  signal: AbortSignal,
): Promise<Record<string, unknown>> {
  try {
    resolveAdvertisedRoute(
      { availability: "ready", method: "POST", href },
      "POST",
    );
  } catch {
    throw new AgentToolError(
      "The agent tools are unavailable because their advertised route is invalid",
      false,
    );
  }

  let session: string | null = null;
  const headers = (): Record<string, string> => ({
    Accept: "application/json, text/event-stream",
    "Content-Type": "application/json",
    ...(session
      ? {
          "Mcp-Session-Id": session,
          "MCP-Protocol-Version": PROTOCOL_VERSION,
        }
      : {}),
  });

  async function post(
    message: Record<string, unknown>,
    id?: number,
  ): Promise<Record<string, unknown>> {
    let response: Response;
    let body: string;
    try {
      response = await fetcher(href, {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ jsonrpc: "2.0", id, ...message }),
        signal,
      });
      session = response.headers.get("Mcp-Session-Id") ?? session;
      body = await response.text();
    } catch (cause) {
      if (signal.aborted) throw cause;
      throw new AgentToolError(
        "Could not reach the SemSource agent tools",
        true,
      );
    }
    if (!response.ok)
      throw new AgentToolError(
        `The agent tools request failed with HTTP ${response.status}`,
        response.status >= 500,
      );
    if (id === undefined) return {};
    const reply = messages(response.headers.get("Content-Type") ?? "", body)
      .map(record)
      .find((item) => item?.id === id);
    const error = record(reply?.error);
    if (error)
      throw new AgentToolError(
        `SemSource refused the MCP request: ${String(error.message)}`,
        false,
      );
    const result = record(reply?.result);
    if (!result) throw unreadable();
    return result;
  }

  // Not awaited and not reported: the reply is already decided. DELETE alone
  // waits for a running tool, so a cancelled one is told to stop first.
  async function close(): Promise<void> {
    if (!session) return;
    if (signal.aborted)
      await fetcher(href, {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          jsonrpc: "2.0",
          method: "notifications/cancelled",
          params: { requestId: REQUEST_ID },
        }),
      });
    await fetcher(href, { method: "DELETE", headers: headers() });
  }

  try {
    await post(
      {
        method: "initialize",
        params: {
          protocolVersion: PROTOCOL_VERSION,
          capabilities: {},
          clientInfo: { name: "semsource-workbench", version: "1" },
        },
      },
      INITIALIZE_ID,
    );
    await post({ method: "notifications/initialized" });
    return await post({ method, params }, REQUEST_ID);
  } finally {
    void close().catch(() => undefined);
  }
}

export async function listReadTools(
  fetcher: typeof fetch,
  href: string,
  signal: AbortSignal,
): Promise<ToolDefinition[]> {
  const { tools } = await request(fetcher, href, "tools/list", {}, signal);
  if (!Array.isArray(tools)) throw unreadable();
  const offered = tools.map(record);
  return READ_TOOLS.flatMap((name) => {
    const tool = offered.find((item) => item?.name === name);
    return tool
      ? [
          {
            name,
            description: String(tool.description ?? ""),
            inputSchema: tool.inputSchema,
          },
        ]
      : [];
  });
}

export async function runReadTool(
  fetcher: typeof fetch,
  href: string,
  tool: ReadTool,
  args: Record<string, unknown>,
  signal: AbortSignal,
): Promise<ToolReply> {
  // The type does not hold at runtime, and the endpoint can change sources.
  if (!READ_TOOLS.includes(tool))
    throw new AgentToolError(
      `The workbench does not run ${String(tool)}`,
      false,
    );
  const result = await request(
    fetcher,
    href,
    "tools/call",
    { name: tool, arguments: args, _meta: { [FULL_IDS]: true } },
    signal,
  );
  const content = Array.isArray(result.content) ? result.content : [];
  const part = record(content[0]);
  const fullIds = (record(record(result._meta)?.[FULL_IDS]) ?? undefined) as
    FullIds | undefined;
  if (content.length !== 1 || typeof part?.text !== "string")
    throw unreadable();
  return { text: part.text, isError: result.isError === true, fullIds };
}
