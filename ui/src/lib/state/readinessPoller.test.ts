import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createReadinessPoller } from "./readinessPoller";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("createReadinessPoller", () => {
  // spec: source-workbench / Readiness display refreshes
  it("keeps polling at the slower interval while ready", () => {
    const refresh = vi.fn();
    const poller = createReadinessPoller(refresh);
    poller.sync(false);
    vi.advanceTimersByTime(29_999);
    expect(refresh).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(refresh).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(30_000);
    expect(refresh).toHaveBeenCalledTimes(2);
    poller.stop();
  });

  it("polls on the interval while not ready", () => {
    const refresh = vi.fn();
    const poller = createReadinessPoller(refresh, 10_000);
    poller.sync(true);
    vi.advanceTimersByTime(10_000);
    expect(refresh).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(20_000);
    expect(refresh).toHaveBeenCalledTimes(3);
  });

  // spec: source-workbench / Readiness display refreshes
  it("changes pace with the verdict and does not reschedule on repeat syncs", () => {
    const refresh = vi.fn();
    const poller = createReadinessPoller(refresh);
    poller.sync(true);
    vi.advanceTimersByTime(6_000);
    poller.sync(true);
    vi.advanceTimersByTime(4_000);
    expect(refresh).toHaveBeenCalledTimes(1);
    poller.sync(false);
    vi.advanceTimersByTime(29_999);
    expect(refresh).toHaveBeenCalledTimes(1);
    poller.sync(true);
    vi.advanceTimersByTime(10_000);
    expect(refresh).toHaveBeenCalledTimes(2);
    poller.stop();
  });

  it("stop() clears an active timer and is safe to call repeatedly", () => {
    const refresh = vi.fn();
    const poller = createReadinessPoller(refresh, 10_000);
    poller.sync(true);
    poller.stop();
    poller.stop();
    vi.advanceTimersByTime(30_000);
    expect(refresh).not.toHaveBeenCalled();
  });
});
