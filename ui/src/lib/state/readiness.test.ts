import { describe, expect, it } from "vitest";
import type { WorkbenchCapabilities } from "$lib/contracts/capabilities";
import {
  deriveReadinessCoverage,
  isFullyReady,
  laggingIndexes,
} from "./readiness";

function readiness(
  overrides: Partial<WorkbenchCapabilities["readiness"]> = {},
): WorkbenchCapabilities["readiness"] {
  return {
    overall: "ready",
    source: { available: true, ready: true, state: "ready" },
    structural_index: { available: true, ready: true, state: "ready" },
    semantic_index: { available: true, ready: true, state: "ready" },
    ...overrides,
  };
}

describe("deriveReadinessCoverage", () => {
  it("is ready only when every advertised signal is ready", () => {
    expect(deriveReadinessCoverage(readiness()).ready).toBe(true);
    expect(
      deriveReadinessCoverage(
        readiness({
          semantic_index: { available: true, ready: false, state: "building" },
        }),
      ).ready,
    ).toBe(false);
  });

  it("does not let a backend overall=ready mask a building semantic index", () => {
    // The backend's own overall field only gates on source + structural index;
    // this is the exact "Ready while Building" defect the coverage must close.
    const value = readiness({
      overall: "ready",
      semantic_index: { available: true, ready: false, state: "building" },
    });
    const coverage = deriveReadinessCoverage(value);
    expect(coverage.ready).toBe(false);
    expect(coverage.building).toEqual(["Semantic index"]);
  });

  it("does not block on a signal that is not advertised at all", () => {
    const value = readiness({
      semantic_index: { available: false, ready: false, state: "unknown" },
    });
    const coverage = deriveReadinessCoverage(value);
    expect(coverage.ready).toBe(true);
    expect(coverage.covered).toEqual(["Sources", "Structural index"]);
  });

  it("names every building signal, not just the first", () => {
    const value = readiness({
      structural_index: { available: true, ready: false, state: "building" },
      semantic_index: { available: true, ready: false, state: "building" },
    });
    expect(deriveReadinessCoverage(value).building).toEqual([
      "Structural index",
      "Semantic index",
    ]);
  });
});

describe("isFullyReady", () => {
  it("is false while capabilities have not loaded", () => {
    expect(isFullyReady(null)).toBe(false);
  });

  it("mirrors the coverage verdict once capabilities are present", () => {
    const capabilities = {
      readiness: readiness({
        semantic_index: { available: true, ready: false, state: "building" },
      }),
    } as WorkbenchCapabilities;
    expect(isFullyReady(capabilities)).toBe(false);
  });

  // spec: source-workbench / Readiness display refreshes
  it("waits for a supported query whose signal has not reported, not for an unsupported one", () => {
    const withSearch = (availability: "not_ready" | "unsupported") =>
      ({
        readiness: readiness({
          semantic_index: { available: false, ready: false, state: "unknown" },
        }),
        queries: { code_search: { availability } },
      }) as unknown as WorkbenchCapabilities;
    expect(isFullyReady(withSearch("not_ready"))).toBe(false);
    expect(isFullyReady(withSearch("unsupported"))).toBe(true);
  });
});

describe("laggingIndexes", () => {
  const waiting = (key: string, message: string) => ({
    availability: "not_ready" as const,
    readiness: [key],
    reason: { code: "dependency_not_ready", message, retryable: true },
  });
  const capabilities = (
    overrides: Partial<WorkbenchCapabilities["readiness"]>,
    queries: WorkbenchCapabilities["queries"],
  ) => ({ readiness: readiness(overrides), queries }) as WorkbenchCapabilities;

  // spec: source-workbench / Readiness display refreshes
  it("takes a building index's reason from a query that waits for it", () => {
    expect(
      laggingIndexes(
        capabilities(
          {
            semantic_index: {
              available: true,
              ready: false,
              state: "building",
            },
          },
          {
            agent_tools: { availability: "ready" },
            code_context: {
              availability: "ready",
              readiness: ["structural_index"],
            },
            code_search: waiting("semantic_index", "Waiting for words"),
          },
        ),
      ),
    ).toEqual([
      {
        label: "Semantic index",
        state: "building",
        reason: "Waiting for words",
      },
    ]);
  });

  // spec: source-workbench / Readiness display refreshes
  it("names both, and prefers a reason of the index's own", () => {
    expect(
      laggingIndexes(
        capabilities(
          {
            structural_index: {
              available: true,
              ready: false,
              state: "building",
            },
            semantic_index: {
              available: false,
              ready: false,
              state: "disabled",
              reason: { code: "not_enabled", message: "Off", retryable: false },
            },
          },
          {
            code_search: waiting("semantic_index", "generic"),
            code_context: waiting("structural_index", "Waiting for links"),
          },
        ),
      ),
    ).toEqual([
      {
        label: "Structural index",
        state: "building",
        reason: "Waiting for links",
      },
      { label: "Semantic index", state: "disabled", reason: "Off" },
    ]);
  });

  // spec: source-workbench / Readiness display refreshes
  it("names none when both are ready", () => {
    expect(laggingIndexes(capabilities({}, {}))).toEqual([]);
  });
});
