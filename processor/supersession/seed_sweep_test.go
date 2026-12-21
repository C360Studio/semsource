package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/nats-io/nats.go"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const (
	seedGone     = "acme.semsource.docs.web.doc.gone"     // its file is missing, it is unmarked
	seedRestored = "acme.semsource.docs.web.doc.restored" // its file is there, it is marked
)

// seedRig is the staleness service's worker over a fake graph, in virtual
// time. The graph holds one root with a missing and a restored file.
type seedRig struct {
	c        *Component
	root     string
	mut      *conflictMutator
	lists    int                              // listings asked for, the readiness probes included
	onList   func(context.Context, int) error // the nth listing's error
	writes   int
	onWrite  func(int) error // the nth marker write's error
	done     []graph.LifecycleRunRequest
	lastErr  error
	failures int
}

func (r *seedRig) RequestClassified(ctx context.Context, _ string, _ []byte, _ time.Duration) ([]byte, error) {
	r.lists++
	if r.onList != nil {
		if err := r.onList(ctx, r.lists); err != nil {
			return nil, err
		}
	}
	return json.Marshal(gtypes.PrefixQueryResponse{
		Entities: []gtypes.EntityState{r.mut.entities[seedGone], r.mut.entities[seedRestored]}})
}

func (r *seedRig) ReadAuthoritative(ctx context.Context, id string) (*gtypes.ExactEntity, error) {
	return r.mut.ReadAuthoritative(ctx, id)
}

func (r *seedRig) Reconcile(ctx context.Context, m projection.ReconcileMutation) (projection.MutationReceipt, error) {
	r.writes++
	if r.onWrite != nil {
		if err := r.onWrite(r.writes); err != nil {
			return projection.MutationReceipt{}, err
		}
	}
	return r.mut.Reconcile(ctx, m)
}

// newSeedRig starts the worker over a graph whose listings onList, when set,
// can fail.
func newSeedRig(t *testing.T, onList func(context.Context, int) error) *seedRig {
	t.Helper()
	r := &seedRig{root: t.TempDir(), onList: onList}
	if err := os.WriteFile(filepath.Join(r.root, "restored.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	entity := func(id, file, reason string) gtypes.EntityState {
		e := replayEntity(id, reason)
		e.Triples[0].Object = file
		e.Triples = append(e.Triples, message.Triple{Subject: id, Predicate: source.EntityLifecycleOwner, Object: "owner-a"})
		return e
	}
	r.mut = &conflictMutator{entities: map[string]gtypes.EntityState{
		seedGone:     entity(seedGone, "gone.md", ""),
		seedRestored: entity(seedRestored, "restored.md", graph.LifecycleReasonPathMissing),
	}}
	runCtx, cancel := context.WithCancel(context.Background())
	q := &prefixQuerier{client: r}
	r.c = &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)), queryClient: q, mutClient: r,
		entityHead:     func(context.Context) (uint64, error) { return 1, nil },
		indexRetryWait: indexRetryWait, cancel: cancel,
	}
	r.c.onLifecyclePass = func(req graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		r.done, r.lastErr = append(r.done, req), err
		if err != nil {
			r.failures++
		}
	}
	r.c.workers.Go(func() { r.c.runLifecycleWorker(runCtx, q) })
	t.Cleanup(func() {
		cancel()
		_ = r.c.workers.Wait(context.Background())
	})
	return r
}

func (r *seedRig) sweep(seed bool) graph.LifecycleRunRequest {
	return graph.LifecycleRunRequest{Org: "acme", Systems: []string{"docs"}, RootPath: r.root,
		Reason: graph.LifecycleReasonPathMissing, Owner: "owner-a", SeedSweep: seed}
}

// markers returns the stale reason of the missing and of the restored file.
func (r *seedRig) markers() [2]string {
	return [2]string{
		tripleString(r.mut.entities[seedGone].Triples, source.EntityLifecycleStale),
		tripleString(r.mut.entities[seedRestored].Triples, source.EntityLifecycleStale),
	}
}

var (
	// repaired: the missing file is marked and the restored one cleared.
	repaired   = [2]string{"path_missing", ""}
	unrepaired = [2]string{"", "path_missing"}
)

func settle(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// bootRefusal is what graph-query answers while graph-ingest is not up.
func bootRefusal() error {
	return errs.ClassifiedCode(errs.ErrorTransient, gtypes.ErrorCodeInternal,
		errors.New("request to graph.ingest.query.prefix: nats: no responders available for request"))
}

// Requests accepted before the graph answers listings wait, in order, and run
// once it does.
// spec: entity-staleness / A seed sweep is not lost to the boot
func TestPassesWaitUntilTheGraphAnswers(t *testing.T) {
	for name, answer := range map[string]error{
		"entities":  nil,
		"too large": errs.ClassifiedCode(errs.ErrorInvalid, "response_too_large", errors.New("too large")),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newSeedRig(t, func(_ context.Context, n int) error {
					if n <= 3 {
						return bootRefusal()
					}
					if n == 4 {
						return answer
					}
					return nil
				})
				first, second := r.sweep(false), r.sweep(false)
				second.Systems = []string{"other"}
				for _, req := range []graph.LifecycleRunRequest{first, second} {
					if _, err := send(t, r.c, req); err != nil {
						t.Fatalf("refused while waiting: %v", err)
					}
				}
				settle(2500 * time.Millisecond)
				if len(r.done) != 0 || r.c.lifecycle.size() != 2 {
					t.Fatalf("%d passes ran and %d wait before the graph answered, want 0 and 2", len(r.done), r.c.lifecycle.size())
				}
				settle(time.Minute)
				if len(r.done) != 2 || r.done[0].Systems[0] != "docs" || r.done[1].Systems[0] != "other" || r.failures != 0 {
					t.Fatalf("passes %+v with %d failures, want docs then other, none failed", r.done, r.failures)
				}
				if got := r.markers(); got != repaired || r.lists != 5 {
					t.Errorf("markers %q after %d listings, want %q after 4 probes and the one listing both passes share", got, r.lists, repaired)
				}
			})
		})
	}
}

// A graph that stays silent for a minute is reported, also when a request to
// it hangs, and the next successful pass clears the report.
// spec: entity-staleness / A seed sweep is not lost to the boot
func TestASilentGraphIsReportedAfterAMinute(t *testing.T) {
	for name, silence := range map[string]func(context.Context) error{
		"refuses": func(context.Context) error { return bootRefusal() },
		"hangs":   func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				r := newSeedRig(t, func(ctx context.Context, _ int) error {
					if time.Since(start) > 2*time.Minute {
						return nil
					}
					ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
					defer cancel()
					return silence(ctx)
				})
				if _, err := send(t, r.c, r.sweep(true)); err != nil {
					t.Fatal(err)
				}
				settle(59 * time.Second)
				if got := r.c.Health().Status; got != "running" {
					t.Fatalf("health %q before a minute, want running", got)
				}
				settle(2 * time.Second)
				if got := r.c.Health().Status; got != "degraded" {
					t.Fatalf("health %q after a minute, want degraded", got)
				}
				settle(3 * time.Minute)
				if got := r.c.Health().Status; got != "running" || r.markers() != repaired {
					t.Errorf("health %q, markers %q after the graph answered, want running and %q", got, r.markers(), repaired)
				}
			})
		})
	}
}

// spec: entity-staleness / A seed sweep is not lost to the boot
func TestStopEndsTheWaitForTheGraph(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSeedRig(t, func(ctx context.Context, _ int) error { <-ctx.Done(); return ctx.Err() })
		settle(90 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := r.c.Stop(ctx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
	})
}

// The graph answers the readiness probe, then a listing or a marker write
// fails. Only a seed sweep runs again, only for failures that can pass, and
// at most three times; no further source event is sent.
// spec: entity-staleness / A seed sweep survives a transient failure
func TestSeedSweepRunsAgainAfterATransientFailure(t *testing.T) {
	timeout := context.DeadlineExceeded
	permanent := errs.Classified(errs.ErrorInvalid, errors.New("bad request"))
	write := func(err error) error {
		return projection.ClassifyMutationError(projection.MutationOperationReconcile, err)
	}
	first := func(n int, err error) func(int) error {
		return func(i int) error {
			if i <= n {
				return err
			}
			return nil
		}
	}
	for _, tc := range []struct {
		name      string
		recurring bool // not a seed sweep
		list      func(int) error
		write     func(int) error
		attempts  int
		want      [2]string
	}{
		{name: "listing times out once", list: first(1, timeout), attempts: 2, want: repaired},
		{name: "listing has no responder once", list: first(1, nats.ErrNoResponders), attempts: 2, want: repaired},
		{name: "graph-query reports an outage twice", list: first(2, bootRefusal()), attempts: 3, want: repaired},
		{name: "listing keeps failing", list: first(99, timeout), attempts: 3, want: unrepaired},
		{name: "listing is refused for good", list: first(99, permanent), attempts: 1, want: unrepaired},
		{name: "a recurring sweep is not run again", recurring: true, list: first(1, timeout), attempts: 1, want: unrepaired},
		{name: "both writes are not delivered", write: first(2, write(natsclient.ErrNotConnected)), attempts: 2, want: repaired},
		{name: "a write's outcome is unknown", write: first(1, write(timeout)), attempts: 2, want: repaired},
		{name: "a write fails for good", write: first(1, write(permanent)), attempts: 1, want: [2]string{"", ""}},
		{name: "one write fails for good beside a transient one", attempts: 1, want: unrepaired, write: func(i int) error {
			return []error{write(timeout), write(permanent), nil, nil}[i-1]
		}},
		{name: "a recurring sweep's write", recurring: true, write: first(1, write(timeout)), attempts: 1, want: [2]string{"", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newSeedRig(t, nil)
				settle(time.Second)
				if r.lists != 1 {
					t.Fatalf("%d readiness probes, want 1", r.lists)
				}
				if tc.list != nil {
					r.onList = func(_ context.Context, n int) error { return tc.list(n - 1) }
				}
				r.onWrite = tc.write
				if _, err := send(t, r.c, r.sweep(!tc.recurring)); err != nil {
					t.Fatal(err)
				}
				settle(time.Hour)
				if got := r.lists - 1; got != tc.attempts {
					t.Errorf("%d attempts, want %d", got, tc.attempts)
				}
				if got := r.markers(); got != tc.want {
					t.Errorf("markers %q, want %q", got, tc.want)
				}
				wantHealth := component.HealthRunning
				if tc.want != repaired {
					wantHealth = component.HealthDegraded
				}
				if got := r.c.Health().Status; got != wantHealth || len(r.done) != 1 {
					t.Errorf("health %q after %d passes, want %q after 1", got, len(r.done), wantHealth)
				}
			})
		})
	}
}

// spec: entity-staleness / A seed sweep survives a transient failure
func TestSeedSweepOverTheEntityLimitIsNotRunAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSeedRig(t, nil)
		r.c.config.MaxEntities = 1
		settle(time.Second)
		if _, err := send(t, r.c, r.sweep(true)); err != nil {
			t.Fatal(err)
		}
		settle(time.Hour)
		if r.lists != 2 || r.lastErr == nil || !strings.Contains(r.lastErr.Error(), "truncated at max_entities") {
			t.Errorf("%d listings, error %v; want the probe and one truncated attempt", r.lists, r.lastErr)
		}
	})
}

// A retried seed sweep keeps its place, and Stop ends its wait.
// spec: entity-staleness / A seed sweep survives a transient failure
func TestSeedSweepRetryKeepsItsPlaceAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSeedRig(t, nil)
		settle(time.Second)
		r.onList = func(_ context.Context, n int) error {
			// 1 is the probe, 2 the first attempt, 3 its re-run, which the
			// later request shares.
			if n == 2 || n > 3 {
				return context.DeadlineExceeded
			}
			return nil
		}
		later := r.sweep(false)
		later.Systems = []string{"other"}
		for _, req := range []graph.LifecycleRunRequest{r.sweep(true), later} {
			if _, err := send(t, r.c, req); err != nil {
				t.Fatal(err)
			}
		}
		settle(10 * time.Second)
		var order []string
		for _, req := range r.done {
			order = append(order, req.Systems[0])
		}
		if want := []string{"docs", "other"}; !reflect.DeepEqual(order, want) || r.failures != 0 {
			t.Fatalf("passes %v with %d failures, want %v and none", order, r.failures, want)
		}

		if _, err := send(t, r.c, r.sweep(true)); err != nil {
			t.Fatal(err)
		}
		settle(time.Second) // its first attempt failed and it waits to run again
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		if err := r.c.Stop(ctx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if r.lists != 4 {
			t.Errorf("%d listings, want 4: no attempt after Stop", r.lists)
		}
	})
}

// spec: entity-staleness / A seed sweep survives a transient failure
func TestSeedSweepFieldOnTheWire(t *testing.T) {
	plain, err := json.Marshal(lifecycleReq("docs"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "seed_sweep") {
		t.Errorf("an unmarked request encodes as %s, want no seed_sweep", plain)
	}
	c := &Component{authority: entityid.Authority{Org: "acme", Platform: "semsource"}}
	links := graph.LinksOnlyRequest("acme")
	links.SeedSweep = true
	if err := c.validateLifecycleRequest(links); err == nil {
		t.Error("a links-only request marked as a seed sweep was accepted")
	}
}
