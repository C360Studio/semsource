import type {
  ReadinessSignal,
  WorkbenchCapabilities,
} from "$lib/contracts/capabilities";

type ReadinessKey = "source" | "structural_index" | "semantic_index";

const READINESS_LABELS: Record<ReadinessKey, string> = {
  source: "Sources",
  structural_index: "Structural index",
  semantic_index: "Semantic index",
};

export interface ReadinessCoverage {
  /** True only when every advertised (available) signal is ready. */
  ready: boolean;
  /** Labels of the signals this computation actually covers. */
  covered: string[];
  /** Labels of covered signals that are not yet ready. */
  building: string[];
}

/**
 * Derives an overall-readiness verdict from ALL THREE readiness signals, not
 * just the backend's own `overall` field (which only gates on source and
 * structural index) — the missing gate is exactly how "Ready" could show
 * while the semantic index is still building (D4). A signal that is not
 * advertised (`available: false`, e.g. a tier that isn't deployed) does not
 * block readiness; one that is advertised and not yet ready does.
 */
export function deriveReadinessCoverage(
  readiness: WorkbenchCapabilities["readiness"],
): ReadinessCoverage {
  const signals: [ReadinessKey, ReadinessSignal][] = [
    ["source", readiness.source],
    ["structural_index", readiness.structural_index],
    ["semantic_index", readiness.semantic_index],
  ];
  const tracked = signals.filter(([, signal]) => signal.available);
  const building = tracked
    .filter(([, signal]) => !signal.ready)
    .map(([key]) => READINESS_LABELS[key]);
  return {
    ready: building.length === 0,
    covered: tracked.map(([key]) => READINESS_LABELS[key]),
    building,
  };
}

/**
 * Whether the page has nothing left to wait for: every advertised signal and
 * every supported query is ready. A signal that has not reported yet is left
 * out of the coverage above, but the query that needs it says `not_ready`.
 */
export function isFullyReady(
  capabilities: WorkbenchCapabilities | null,
): boolean {
  return (
    capabilities !== null &&
    deriveReadinessCoverage(capabilities.readiness).ready &&
    Object.values(capabilities.queries).every(
      (query) => query.availability !== "not_ready",
    )
  );
}

export interface LaggingIndex {
  label: string;
  state: string;
  reason?: string;
}

/**
 * The indexes that are not ready, each with the reason the backend supplies. An
 * index that is only building carries none on its own signal; the queries that
 * depend on it do.
 */
export function laggingIndexes(
  capabilities: WorkbenchCapabilities,
): LaggingIndex[] {
  return (["structural_index", "semantic_index"] as const).flatMap((key) => {
    const signal = capabilities.readiness[key];
    if (signal.ready) return [];
    const reason =
      signal.reason ??
      Object.values(capabilities.queries).find(
        (query) =>
          query.availability !== "ready" && query.readiness?.includes(key),
      )?.reason;
    return [
      {
        label: READINESS_LABELS[key],
        state: signal.state,
        reason: reason?.message,
      },
    ];
  });
}
