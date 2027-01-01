import { readLimits, type FusionLimits } from "./fusion";

function counted(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function unreadCause(reason: string, count: number): string {
  if (reason === "error") return counted(count, "read error", "read errors");
  return `${count} ${reason.replaceAll("_", " ")}`;
}

/** Plain sentences for what the backend says this answer does not cover. */
export function answerCaveats(response: FusionLimits): string[] {
  const caveats: string[] = [];

  // Also set when a read failed, so the line names no cause and claims no loss.
  if (response.graph?.truncated) {
    caveats.push("Some facts, relationships or evidence may be missing.");
  }

  const unread = response.unhydrated ?? [];
  if (unread.length > 0) {
    const counts = new Map<string, number>();
    for (const { reason } of unread)
      counts.set(reason, (counts.get(reason) ?? 0) + 1);
    const causes = [...counts]
      .map(([reason, count]) => unreadCause(reason, count))
      .join(", ");
    caveats.push(
      `${counted(
        unread.length,
        "match could not be read and is not shown",
        "matches could not be read and are not shown",
      )} (${causes}).`,
    );
  }

  // The largest count any one read reported, so it is not worded as a total.
  if (response.damaged_entities) {
    caveats.push(
      `One graph read skipped ${counted(
        response.damaged_entities,
        "damaged entity",
        "damaged entities",
      )}. Some results, links or suggestions may be missing.`,
    );
  }

  // Counts the whole index and is normal while indexing, so it claims no fault.
  if (response.bodies_not_indexed) {
    caveats.push(
      `The word index lacked the full text of ${counted(
        response.bodies_not_indexed,
        "entity",
        "entities",
      )}. A word search could miss matches in that text.`,
    );
  }

  if (response.excluded?.length) {
    const terms = response.excluded.map((term) => `“${term}”`).join(", ");
    caveats.push(
      `The word search left out entities containing any of these terms: ${terms}.`,
    );
  }

  const merge = response.merge;
  // A failed merge keeps the detail "merged", so `honoured` is read first.
  if (merge && !merge.honoured) {
    const reason = merge.reason ? `. Reason: ${merge.reason}` : "";
    const code = merge.code ? ` (code: ${merge.code})` : "";
    caveats.push(
      `Only the word search contributed to finding matches${reason}${code}.`,
    );
  } else if (merge?.detail === "index_not_ready") {
    caveats.push(
      "The word index was not ready. Only search by meaning contributed to finding matches.",
    );
  }

  return caveats;
}

function deferral(reason: unknown): string {
  if (reason === "index_not_ready")
    return "The answer was deferred: an index had not reported ready, so this reply is not an empty result.";
  if (reason === "all_seeds_unhydrated")
    return "The answer was deferred: matches were found but none could be read, so this reply is not an empty result.";
  return "The answer was withheld, so this reply is not an empty result.";
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Limits set inside a reply that its top-level `truncated` does not count. The
 * others nested there (a dependents `note`, `hints[].reason`,
 * `dependency_matches.error`, `retrieval.note`) already say it in words.
 */
function nestedCaveats(item: Record<string, unknown>): string[] {
  const caveats: string[] = [];
  const entries = (value: unknown) =>
    (Array.isArray(value)
      ? value
      : Object.values(isRecord(value) ? value : {})
    ).filter(isRecord);

  if (entries(item.nodes).some((node) => node.relations_truncated === true))
    caveats.push("Some relationships of a listed result are not shown.");
  if (isRecord(item.impact) && item.impact.truncated === true)
    caveats.push(
      "The impact counts are lower bounds: more symbols and files may be affected.",
    );
  if (entries(item.dependents).some((page) => "next_offset" in page))
    caveats.push(
      "More dependents are on another page: run the tool again with offset set to next_offset.",
    );
  if (entries(item.unlinked_mentions).some((list) => list.complete === false))
    caveats.push(
      "Some mentions in a listed passage could not be checked, so they are neither linked nor listed as unlinked.",
    );
  if (isRecord(item.path) && item.path.truncated === true)
    caveats.push("The path walk left out some entities it found.");
  return caveats;
}

/** Plain sentences for what any tool's reply says it does not cover. */
export function replyCaveats(reply: unknown): string[] {
  if (!isRecord(reply)) return [];
  const item = reply;
  const caveats: string[] = [];
  if (item.deferred === true) caveats.push(deferral(item.defer_reason));
  if (item.truncated === true || item.paths_truncated === true)
    caveats.push(
      "The server truncated this reply; what it lists is not complete.",
    );
  caveats.push(...nestedCaveats(item));
  // A comparison can list every change and still lack bodies.
  const { omitted_bodies: omitted, failed_bodies: failed } = item;
  if (typeof omitted === "number" && omitted > 0)
    caveats.push(
      `${counted(omitted, "body was", "bodies were")} skipped for size.`,
    );
  if (typeof failed === "number" && failed > 0)
    caveats.push(`${counted(failed, "body", "bodies")} could not be read.`);
  return [...caveats, ...answerCaveats(readLimits(item))];
}

/** Why a result has no body, for a reason this workbench knows. */
export function missingBodyText(reason: unknown): string | undefined {
  if (reason === "error") return "The body could not be read.";
  if (reason === "not_found") return "This lookup did not find the body.";
  return undefined;
}
