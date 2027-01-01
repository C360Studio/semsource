import type { FusionResponse } from "./fusion";

function counted(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function unreadCause(reason: string, count: number): string {
  if (reason === "error") return counted(count, "read error", "read errors");
  return `${count} ${reason.replaceAll("_", " ")}`;
}

/** Plain sentences for what the backend says this answer does not cover. */
export function answerCaveats(response: FusionResponse): string[] {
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
