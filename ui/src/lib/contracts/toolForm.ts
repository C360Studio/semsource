export type ToolFieldKind = "text" | "integer" | "boolean";

export interface ToolField {
  name: string;
  kind: ToolFieldKind;
  description: string;
  required: boolean;
}

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

const KINDS: Record<string, ToolFieldKind> = {
  string: "text",
  integer: "integer",
  boolean: "boolean",
};

/**
 * The inputs for a tool's arguments, from the JSON Schema the server gives
 * agents. An optional Go pointer is typed ["null", …]. An argument of any other
 * type fails loudly rather than leaving the person without it.
 */
export function toolFields(inputSchema: unknown): ToolField[] {
  const schema = record(inputSchema);
  const required = Array.isArray(schema?.required) ? schema.required : [];
  return Object.entries(record(schema?.properties) ?? {}).map(
    ([name, value]) => {
      const property = record(value);
      const types = [property?.type].flat().filter((type) => type !== "null");
      const kind = types.length === 1 ? KINDS[String(types[0])] : undefined;
      if (!kind)
        throw new Error(
          `This workbench has no input for the argument ${name} (${types.join(", ")})`,
        );
      return {
        name,
        kind,
        description:
          typeof property?.description === "string" ? property.description : "",
        required: required.includes(name),
      };
    },
  );
}

/**
 * The arguments to send. An empty input is left out. A number that is not one is
 * sent as typed, so the server refuses it as it would refuse an agent.
 */
export function toolArguments(
  fields: ToolField[],
  values: Record<string, string>,
): Record<string, unknown> {
  return Object.fromEntries(
    fields.flatMap(({ name, kind }): [string, unknown][] => {
      const value = values[name] ?? "";
      if (value === "") return [];
      if (kind === "boolean") return [[name, value === "true"]];
      if (kind === "integer" && /^-?\d+(\.\d+)?$/.test(value.trim()))
        return [[name, Number(value)]];
      return [[name, value]];
    }),
  );
}
