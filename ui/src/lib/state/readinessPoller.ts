/**
 * Drives the repeating background refresh: fast while the workbench is not
 * ready or its last check failed, slower once everything is ready, so that a
 * later failure still shows. Framework-agnostic and directly testable, matching the
 * `state/bootstrap.ts` controller style.
 */
export interface ReadinessPoller {
  /** Start the timer, or change its pace when the verdict changed. */
  sync(notReady: boolean): void;
  /** Stop the timer; safe to call repeatedly. */
  stop(): void;
}

export function createReadinessPoller(
  refresh: () => void,
  notReadyMs = 10_000,
  readyMs = 30_000,
): ReadinessPoller {
  let timer: ReturnType<typeof setInterval> | undefined;
  let pace: number | null = null;
  function stop(): void {
    clearInterval(timer);
    pace = null;
  }
  return {
    sync(notReady: boolean): void {
      const next = notReady ? notReadyMs : readyMs;
      if (next === pace) return;
      stop();
      pace = next;
      timer = setInterval(refresh, next);
    },
    stop,
  };
}
