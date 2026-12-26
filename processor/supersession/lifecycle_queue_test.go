package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// blockingRequester answers graph.query.prefix with an empty page, but only
// once release is closed; until then every query blocks on it or on ctx. Each
// query that starts announces itself on entered.
type blockingRequester struct {
	entered chan struct{}
	release chan struct{}
}

func newBlockingRequester() *blockingRequester {
	return &blockingRequester{entered: make(chan struct{}, 512), release: make(chan struct{})}
}

func (r *blockingRequester) RequestClassified(ctx context.Context, _ string, _ []byte, _ time.Duration) ([]byte, error) {
	r.entered <- struct{}{}
	select {
	case <-r.release:
		return []byte(`{"entities":[]}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type passResult struct {
	req graph.LifecycleRunRequest
	err error
}

// queueComponent is a supersession component whose lifecycle worker runs on a
// context the test owns, reporting every finished pass on the returned channel.
func queueComponent(t *testing.T, r *blockingRequester) (*Component, chan passResult) {
	t.Helper()
	c, results, _ := queueComponentWith(t, r, &replayMutator{})
	return c, results
}

// queueComponentWith is queueComponent over any prefix client and mutator. The
// returned channel closes when the worker's run context is cancelled, as Stop
// cancels it.
func queueComponentWith(t *testing.T, client interface {
	RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error)
}, mut lifecycleMutator) (*Component, chan passResult, chan struct{}) {
	t.Helper()
	results := make(chan passResult, 512)
	runCtx, cancel := context.WithCancel(context.Background())
	cancelled := make(chan struct{})
	var once sync.Once
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: client}, mutClient: mut,
		cancel: func() { cancel(); once.Do(func() { close(cancelled) }) },
	}
	c.onLifecyclePass = func(req graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		results <- passResult{req: req, err: err}
	}
	c.workers.Go(func() { c.runLifecycleQueue(runCtx) })
	t.Cleanup(func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("lifecycle worker not joined: %v", err)
		}
	})
	return c, results, cancelled
}

func lifecycleReq(systems ...string) graph.LifecycleRunRequest {
	return graph.LifecycleRunRequest{Org: "acme", Systems: systems, Reason: graph.LifecycleReasonFileDeleted,
		Owner: "owner-a", RootPath: "/repo"}
}

func send(t *testing.T, c *Component, req graph.LifecycleRunRequest) (graph.LifecycleRunResponse, error) {
	t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := c.handleLifecycleRun(context.Background(), data)
	if err != nil {
		return graph.LifecycleRunResponse{}, err
	}
	var resp graph.LifecycleRunResponse
	if err := json.Unmarshal(reply, &resp); err != nil {
		t.Fatal(err)
	}
	return resp, nil
}

func waitEntered(t *testing.T, r *blockingRequester) {
	t.Helper()
	select {
	case <-r.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the queued pass never started")
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestLifecycleRequestIsAcceptedWhileItsPassBlocks(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)

	resp, err := send(t, c, lifecycleReq("docs"))
	if err != nil {
		t.Fatalf("valid request refused: %v", err)
	}
	if !resp.Accepted {
		t.Fatalf("reply = %+v, want accepted", resp)
	}
	// The reply is already in hand; the pass it queued starts and cannot finish
	// until the test releases it.
	waitEntered(t, r)
	select {
	case res := <-results:
		t.Fatalf("pass finished before release: %+v", res)
	default:
	}
	close(r.release)
	select {
	case res := <-results:
		if res.err != nil {
			t.Fatalf("released pass failed: %v", res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("released pass never finished")
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
func TestInvalidLifecycleRequestIsRefusedAndNotQueued(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	noReason := lifecycleReq("docs")
	noReason.Reason = ""
	otherOrg := lifecycleReq("docs")
	otherOrg.Org = "other"
	removed := lifecycleReq("docs")
	removed.Reason, removed.RootPath, removed.Owner = graph.LifecycleReasonSourceRemoved, "", ""
	noSystems := lifecycleReq()
	bothOracles := lifecycleReq("docs")
	bothOracles.Absent = []string{"a.md"}
	noOwner := lifecycleReq("docs")
	noOwner.Owner = ""
	symbolNoOracle := lifecycleReq("docs")
	symbolNoOracle.Reason, symbolNoOracle.RootPath, symbolNoOracle.Owner = graph.LifecycleReasonSymbolRemoved, "", ""
	declarationNoOracle := lifecycleReq("docs")
	declarationNoOracle.Reason, declarationNoOracle.RootPath, declarationNoOracle.Owner = graph.LifecycleReasonDeclarationRemoved, "", ""
	deletedSweep := lifecycleReq("docs")
	deletedSweep.Reason, deletedSweep.Deleted = graph.LifecycleReasonPathMissing, []string{"q.go"}
	deletedAbsent := lifecycleReq("docs")
	deletedAbsent.RootPath, deletedAbsent.Absent, deletedAbsent.Deleted = "", []string{"q.go"}, []string{"q.go"}
	deletedEscapes := lifecycleReq("docs")
	deletedEscapes.Deleted = []string{"a.go", "../q.go"}
	deletedRoot := lifecycleReq("docs")
	deletedRoot.Deleted = []string{"./"}

	for name, tt := range map[string]struct {
		req  graph.LifecycleRunRequest
		want string
	}{
		"no reason":      {noReason, "reason is required"},
		"another org":    {otherOrg, "differs from deployment authority"},
		"source removed": {removed, "SOURCE_LIFECYCLE_UNAVAILABLE"},
		"no systems":     {noSystems, "org and systems are required"},
		"two oracles":    {bothOracles, "mutually exclusive"},
		"no owner":       {noOwner, "owner is required"},
		// #458 review round 1, finding 3: an unconditional pass would stamp
		// symbol_removed on every entity in scope and readers would hide it.
		"symbol removed without an oracle": {symbolNoOracle, "needs a liveness oracle"},
		// #421 D2: declaration_removed is derived from a manifest listing.
		"declaration removed without an oracle": {declarationNoOracle, "needs a liveness oracle"},
		// Round 2, finding 3: only a watch delete names an observed path.
		"deleted on a sweep request": {deletedSweep, "deleted needs reason"},
		"deleted without a root":     {deletedAbsent, "deleted needs reason"},
		"deleted outside the root":   {deletedEscapes, "not a path below the root"},
		"deleted root":               {deletedRoot, "not a path below the root"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := send(t, c, tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want one containing %q", err, tt.want)
			}
			if n := c.lifecycle.size(); n != 0 {
				t.Fatalf("refused request left %d pending", n)
			}
		})
	}
	if _, err := c.handleLifecycleRun(context.Background(), []byte("{")); err == nil {
		t.Fatal("undecodable request accepted")
	}
	select {
	case <-r.entered:
		t.Fatal("a refused request started a pass")
	default:
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestIdenticalPendingLifecycleRequestsMerge(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)

	if _, err := send(t, c, lifecycleReq("a", "b")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r) // the first request is now running, not pending
	// Identical to the running pass: queued, since that pass may already have
	// read the state this request is about.
	for _, req := range []graph.LifecycleRunRequest{lifecycleReq("a", "b"), lifecycleReq("b", "a"), lifecycleReq("a", "b"), lifecycleReq("c")} {
		resp, err := send(t, c, req)
		if err != nil || !resp.Accepted {
			t.Fatalf("send %v: resp=%+v err=%v", req.Systems, resp, err)
		}
	}
	if n := c.lifecycle.size(); n != 2 {
		t.Fatalf("pending = %d, want 2 (identical requests merged, a different one kept)", n)
	}
	close(r.release)
	var ran []string
	for i := 0; i < 3; i++ {
		select {
		case res := <-results:
			if res.err != nil {
				t.Fatalf("pass %d failed: %v", i, res.err)
			}
			ran = append(ran, strings.Join(res.req.Systems, ","))
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d passes finished: %v", i, ran)
		}
	}
	// The hook runs before the worker takes its next request, so a merged
	// duplicate would still be pending here.
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("passes %v ran, %d still pending", ran, n)
	}
	if want := "a,b a,b c"; strings.Join(ran, " ") != want {
		t.Fatalf("passes ran %q, want %q", strings.Join(ran, " "), want)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestFullLifecycleQueueRefusesRequest(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	for i := 0; i < lifecycleQueueLimit; i++ {
		if _, err := send(t, c, lifecycleReq(fmt.Sprintf("s%d", i))); err != nil {
			t.Fatalf("request %d refused below the bound: %v", i, err)
		}
	}
	if _, err := send(t, c, lifecycleReq("one-too-many")); err == nil || !strings.Contains(err.Error(), "lifecycle queue full") {
		t.Fatalf("err = %v, want lifecycle queue full", err)
	}
	if n := c.lifecycle.size(); n != lifecycleQueueLimit {
		t.Fatalf("pending = %d, want %d", n, lifecycleQueueLimit)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestStopEndsRunningLifecyclePass(t *testing.T) {
	r := newBlockingRequester() // never released: only cancellation ends the pass
	c, results := queueComponent(t, r)
	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	if _, err := send(t, c, lifecycleReq("queued")); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop during a blocked pass: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("Stop returned only after its context ended")
	}
	// Stop joined the worker, so the cancelled pass has already reported.
	select {
	case res := <-results:
		if res.err == nil || strings.Join(res.req.Systems, ",") != "running" {
			t.Fatalf("running pass reported %+v, want a cancellation error", res)
		}
	default:
		t.Fatal("Stop returned without the running pass ending")
	}
	select {
	case res := <-results:
		t.Fatalf("a queued pass ran after Stop: %+v", res)
	default:
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("Stop left %d pending requests", n)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestIdenticalAbsentRequestsDoNotMerge(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)
	absent := func(paths ...string) graph.LifecycleRunRequest {
		req := lifecycleReq("bucket")
		req.RootPath, req.Absent = "", paths
		return req
	}

	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	// Each Absent set is the bucket as the source saw it when sending. Were the
	// third merged into the first, the second would run last and clear x.
	order := []graph.LifecycleRunRequest{absent("x"), absent("y"), absent("x")}
	for _, req := range order {
		if resp, err := send(t, c, req); err != nil || !resp.Accepted {
			t.Fatalf("send absent %v: resp=%+v err=%v", req.Absent, resp, err)
		}
	}
	if n := c.lifecycle.size(); n != len(order) {
		t.Fatalf("pending = %d, want %d (Absent requests never merge)", n, len(order))
	}
	close(r.release)
	var ran []string
	for i := 0; i < 1+len(order); i++ {
		select {
		case res := <-results:
			if res.err != nil {
				t.Fatalf("pass %d failed: %v", i, res.err)
			}
			ran = append(ran, strings.Join(res.req.Systems, ",")+":"+strings.Join(res.req.Absent, ","))
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d passes finished: %v", i, ran)
		}
	}
	if want := "running: bucket:x bucket:y bucket:x"; strings.Join(ran, " ") != want {
		t.Fatalf("passes ran %q, want %q", strings.Join(ran, " "), want)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestLifecycleRequestDuringStopIsRefused(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	c.lifecycle.close() // what Stop does first
	if _, err := send(t, c, lifecycleReq("docs")); err == nil || !strings.Contains(err.Error(), "supersession stopping") {
		t.Fatalf("err = %v, want supersession stopping", err)
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("a request refused during Stop left %d pending", n)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestLifecycleAdmissionRacingStopIsRefused(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)
	// Park a handler between validation and admission, run a whole Stop in
	// that gap, then let the handler go on: the request it carries must not
	// be accepted into a queue whose worker is gone.
	validated, admit := make(chan struct{}), make(chan struct{})
	c.beforeLifecycleAdmit = func() { close(validated); <-admit }
	replied := make(chan error, 1)
	go func() { _, err := send(t, c, lifecycleReq("docs")); replied <- err }()
	<-validated

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	close(admit)
	if err := <-replied; err == nil || !strings.Contains(err.Error(), "supersession stopping") {
		t.Fatalf("request admitted after Stop: err = %v, want supersession stopping", err)
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("request left pending after Stop: %d", n)
	}
	select {
	case res := <-results:
		t.Fatalf("a pass ran after Stop: %+v", res)
	default:
	}
}

// ownedDoc is a document owned by owner-a whose artifact is at path.
func ownedDoc(n int, path string) gtypes.EntityState {
	id := fmt.Sprintf("acme.semsource.docs.web.doc.d%d", n)
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: path},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: "owner-a"},
	}}
}

// gatedMutator holds its first Reconcile until cancelled closes, then counts
// every call it receives.
type gatedMutator struct {
	calls     atomic.Int32
	entered   chan struct{}
	cancelled chan struct{}
}

// ReadAuthoritative is never reached: these passes remember no marked entity.
func (m *gatedMutator) ReadAuthoritative(context.Context, string) (*gtypes.ExactEntity, error) {
	return nil, errors.New("gatedMutator: unexpected exact read")
}

func (m *gatedMutator) Reconcile(ctx context.Context, _ projection.ReconcileMutation) (projection.MutationReceipt, error) {
	if m.calls.Add(1) == 1 {
		close(m.entered)
		<-m.cancelled
		return projection.MutationReceipt{}, ctx.Err()
	}
	return projection.MutationReceipt{}, nil
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestStopDuringStatScanProbesNoFurther(t *testing.T) {
	pages := map[string]gtypes.PrefixQueryResponse{"": {Entities: []gtypes.EntityState{
		ownedDoc(1, "a.md"), ownedDoc(2, "b.md"), ownedDoc(3, "c.md"),
	}}}
	mut := &gatedMutator{entered: make(chan struct{}), cancelled: make(chan struct{})}
	c, results, cancelled := queueComponentWith(t, &replayRequester{pages: pages}, mut)
	// The first probe stands in for a slow mount: it returns only once Stop
	// has cancelled the pass.
	var probes atomic.Int32
	probing := make(chan struct{})
	c.onLifecycleStat = func(string) {
		if probes.Add(1) == 1 {
			close(probing)
			<-cancelled
		}
	}
	req := lifecycleReq("docs")
	req.RootPath = t.TempDir() // empty, so every path is missing
	if _, err := send(t, c, req); err != nil {
		t.Fatal(err)
	}
	<-probing

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop during the scan: %v", err)
	}
	if n := probes.Load(); n != 1 {
		t.Fatalf("%d paths probed, want 1: no probe starts after cancellation", n)
	}
	if n := mut.calls.Load(); n != 0 {
		t.Fatalf("%d mutations after a cancelled scan, want 0", n)
	}
	if res := <-results; !errors.Is(res.err, context.Canceled) {
		t.Fatalf("pass ended with %v, want cancellation", res.err)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestStopDuringMutationsWritesNoFurther(t *testing.T) {
	pages := map[string]gtypes.PrefixQueryResponse{"": {Entities: []gtypes.EntityState{
		ownedDoc(1, "gone.md"), ownedDoc(2, "gone.md"), ownedDoc(3, "gone.md"),
	}}}
	mut := &gatedMutator{entered: make(chan struct{})}
	c, results, cancelled := queueComponentWith(t, &replayRequester{pages: pages}, mut)
	mut.cancelled = cancelled
	req := lifecycleReq("docs")
	req.RootPath, req.Absent = "", []string{"gone.md"}
	if _, err := send(t, c, req); err != nil {
		t.Fatal(err)
	}
	<-mut.entered

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop during the mutations: %v", err)
	}
	if n := mut.calls.Load(); n != 1 {
		t.Fatalf("%d mutations, want 1: none starts after cancellation", n)
	}
	if res := <-results; !errors.Is(res.err, context.Canceled) {
		t.Fatalf("pass ended with %v, want cancellation", res.err)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestWatchDeleteBurstStaysOnePendingPass(t *testing.T) {
	// #458 review round 2, finding 3 follow-up: each watch delete names its
	// path, so requests differ only in Deleted. A pending one absorbs the
	// next one's paths: a checkout that deletes 400 files queues one pass
	// carrying all 400, not 256 passes and 144 refusals.
	var q lifecycleQueue
	var want []string
	for i := range 400 {
		p := fmt.Sprintf("pkg/f%03d.go", i)
		want = append(want, p)
		req := lifecycleReq("sys")
		req.Deleted = []string{p}
		merged, err := q.push(normalizeLifecycleRequest(req))
		if err != nil {
			t.Fatalf("delete %d refused: %v", i, err)
		}
		if merged != (i > 0) {
			t.Fatalf("delete %d merged = %v", i, merged)
		}
	}
	if q.size() != 1 || !slices.Equal(q.pending[0].Deleted, want) {
		t.Fatalf("pending = %d, deleted %d paths; want 1 carrying all 400", q.size(), len(q.pending[0].Deleted))
	}
	// A request that differs in more than Deleted is still its own pass.
	sweep := lifecycleReq("sys")
	sweep.Reason = graph.LifecycleReasonPathMissing
	if merged, err := q.push(normalizeLifecycleRequest(sweep)); err != nil || merged || q.size() != 2 {
		t.Fatalf("a sweep request merged=%v err=%v size=%d, want its own slot", merged, err, q.size())
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestWatchDeleteDoesNotJumpAnOlderSnapshot(t *testing.T) {
	// Review round 3, finding 4: delete a.go, a completed Absent snapshot of
	// the same scope taken while b.go existed, then delete b.go. Merged into
	// the first slot, b.go's delete would run before the snapshot, which
	// would then clear it. It keeps its own slot after the snapshot; spellings
	// of one path are one path.
	var q lifecycleQueue
	delA, delB := lifecycleReq("sys"), lifecycleReq("sys")
	delA.Deleted, delB.Deleted = []string{"./a.go"}, []string{"b.go"}
	snap := lifecycleReq("sys")
	snap.RootPath, snap.Absent = "", []string{}
	for _, req := range []graph.LifecycleRunRequest{delA, snap, delB} {
		if merged, err := q.push(normalizeLifecycleRequest(req)); err != nil || merged {
			t.Fatalf("push %+v: merged=%v err=%v, want its own slot", req, merged, err)
		}
	}
	var got [][]string
	for _, r := range q.pending {
		got = append(got, r.Deleted)
	}
	want := [][]string{{"a.go"}, nil, {"b.go"}}
	if len(got) != 3 || !slices.Equal(got[0], want[0]) || got[1] != nil || !slices.Equal(got[2], want[2]) {
		t.Fatalf("pending deleted = %v, want %v in order", got, want)
	}
	// A later delete after b.go's joins b.go's slot: the burst still collapses.
	delC := lifecycleReq("sys")
	delC.Deleted = []string{"c.go"}
	if merged, err := q.push(normalizeLifecycleRequest(delC)); err != nil || !merged || !slices.Equal(q.pending[2].Deleted, []string{"b.go", "c.go"}) {
		t.Fatalf("c.go merged=%v err=%v pending=%v, want it joined to b.go's slot", merged, err, q.pending[2].Deleted)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestWatchDeleteJoinsOnlyTheNewestNamingRequest(t *testing.T) {
	// Graph-event specialist on 7122a24. A snapshot whose systems overlap the
	// deletes' without being equal still judges their entities, so b.go's
	// delete keeps its slot behind it. A pending request naming no deletes
	// keeps its own reason for unnamed paths, so it absorbs none.
	var q lifecycleQueue
	delA, delB := lifecycleReq("s1"), lifecycleReq("s1")
	delA.Deleted, delB.Deleted = []string{"a.go"}, []string{"b.go"}
	snap := lifecycleReq("s1", "s2")
	snap.RootPath, snap.Absent = "", []string{}
	for _, req := range []graph.LifecycleRunRequest{delA, snap, delB} {
		if merged, err := q.push(normalizeLifecycleRequest(req)); err != nil || merged {
			t.Fatalf("push %+v: merged=%v err=%v, want its own slot", req, merged, err)
		}
	}

	var legacyFirst lifecycleQueue
	if _, err := legacyFirst.push(normalizeLifecycleRequest(lifecycleReq("s1"))); err != nil {
		t.Fatal(err)
	}
	if merged, err := legacyFirst.push(normalizeLifecycleRequest(delB)); err != nil || merged || legacyFirst.size() != 2 {
		t.Fatalf("a delete merged=%v err=%v size=%d into a request naming none, want its own slot",
			merged, err, legacyFirst.size())
	}
	if legacyFirst.pending[0].Deleted != nil {
		t.Errorf("the legacy request gained deleted paths %v", legacyFirst.pending[0].Deleted)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestRepeatedDeleteStaysBehindASnapshot(t *testing.T) {
	// Review round 4, finding 3: a delete naming q.go, an Absent snapshot of
	// the same scope taken while q.go existed, then the same delete again,
	// sent through the handler while another pass runs. All three are queued
	// and run in arrival order, so replaying their decisions in that order
	// leaves q.go file_deleted; merged into the first slot, the snapshot
	// would run last and clear it.
	r := newBlockingRequester()
	c, results := queueComponent(t, r)
	if _, err := send(t, c, lifecycleReq("other")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	del := lifecycleReq("sys")
	del.Deleted = []string{"q.go"}
	snap := lifecycleReq("sys")
	snap.RootPath, snap.Absent = "", []string{}
	for _, req := range []graph.LifecycleRunRequest{del, snap, del} {
		if resp, err := send(t, c, req); err != nil || !resp.Accepted {
			t.Fatalf("send: resp=%+v err=%v", resp, err)
		}
	}
	if n := c.lifecycle.size(); n != 3 {
		t.Fatalf("pending = %d, want 3 (the repeat stays behind the snapshot)", n)
	}
	close(r.release)
	var ran []graph.LifecycleRunRequest
	for len(ran) < 4 {
		select {
		case res := <-results:
			ran = append(ran, res.req)
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d passes finished", len(ran))
		}
	}

	const qFile = "acme.semsource.sys.golang.file.q-go"
	g := []gtypes.EntityState{codeNode(qFile, semsourceast.TypeFile, "q.go", "", "")}
	for _, req := range ran[1:] {
		stat := func(string) bool { return false } // q.go is gone when each delete's pass runs
		if req.Absent != nil {
			if req.Deleted != nil {
				t.Fatalf("the snapshot gained deleted paths %v", req.Deleted)
			}
			stat, _ = livenessOracle(req) // the snapshot: q.go present
		}
		toMark, toClear, _ := decideRequest(g, req, stat)
		g = applyPass(g, toMark, toClear)
	}
	if got := staleReason(g[0].Triples); got != graph.LifecycleReasonFileDeleted {
		t.Fatalf("q.go = %q after the passes ran in order %+v, want file_deleted", got, ran[1:])
	}
}
