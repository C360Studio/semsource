package supersession

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/c360studio/semsource/graph"
)

// TestACoveringSuccessArmsTheNextAlarm: with the production clock and timer
// in virtual time, A's alarm has been raised when a pass covering A, held at
// the run gate, succeeds; B, accepted while it waited, is now the oldest owed
// request, and C, accepted later, sets the stop. B's own alarm comes 30
// minutes after B, not at C's stop (review round 7).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestACoveringSuccessArmsTheNextAlarm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, _, _ := linkedWorld()
		w.notReached = 1 << 20
		r := newLinksRig(t, w, func(c *Component) {
			c.now, c.clockAfter, c.onLinksWatched = nil, nil, nil
		})
		start := time.Now()
		sleepUntil := func(d time.Duration) {
			time.Sleep(time.Until(start.Add(d)))
			synctest.Wait()
		}
		sendLinksOnly(t, r.c) // A0
		sleepUntil(20 * time.Minute)
		sendLinksOnly(t, r.c) // A1, so retrying outlives A0's alarm
		sleepUntil(bound + time.Second)
		r.health("degraded", 1) // A0's alarm

		releaseGate, err := r.c.runGate.acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		sleepUntil(bound + time.Second + linksOnlyRetryWait) // a retry pass, covering A, waits at the gate
		bAt := time.Since(start)
		sendLinksOnly(t, r.c) // B
		sleepUntil(40 * time.Minute)
		sendLinksOnly(t, r.c) // C: the stop is C + 30 minutes
		w.notReached = 0
		gate := holdGateAfter(r.c, func(req graph.LifecycleRunRequest) bool { return req.LinksOnly })
		releaseGate()
		synctest.Wait() // the covering pass succeeds; B and C's pass waits at the gate
		r.health("running", 1)

		sleepUntil(bAt + bound + time.Second)
		r.health("degraded", 2) // B's alarm, before C's stop
		(<-gate)()
	})
}
