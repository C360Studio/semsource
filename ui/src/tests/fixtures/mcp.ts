// Raw answers of the real MCP endpoint. processor/mcp-gateway's
// TestWorkbenchExchangesMatchTheEndpoint fails when the endpoint answers otherwise.
import recorded from "./mcp-exchanges.json";

export type ExchangeName = keyof typeof recorded;

export function exchange(name: ExchangeName): Response {
  const { status, content_type, session, body } = recorded[name];
  return new Response(status === 204 ? null : body, {
    status,
    headers: {
      ...(content_type ? { "Content-Type": content_type } : {}),
      ...(session ? { "Mcp-Session-Id": "session-1" } : {}),
    },
  });
}

function result(name: ExchangeName): Record<string, unknown> {
  const data = recorded[name].body.split("data: ")[1];
  return (JSON.parse(data) as { result: Record<string, unknown> }).result;
}

/** The text an agent reads in a recorded tool reply. */
export function replyText(name: ExchangeName): string {
  return (result(name).content as { text: string }[])[0].text;
}

export function toolList(): {
  name: string;
  description: string;
  inputSchema: unknown;
}[] {
  return result("tools_list").tools as ReturnType<typeof toolList>;
}
