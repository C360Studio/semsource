package linkvis

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const dcTitle = ast.DcTitle

const (
	method  = "acme.semsource.svc.golang.method.natsclient-client-go-Client-Close"
	client  = "acme.semsource.svc.golang.struct.natsclient-client-go-Client"
	passage = "acme.semsource.docs.web.chunk.p"
)

var (
	seedAt = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	oldAt  = seedAt.Add(-24 * time.Hour)
)

func tr(subject, predicate string, object any, at time.Time) message.Triple {
	return message.Triple{Subject: subject, Predicate: predicate, Object: object, Source: "semsource", Timestamp: at}
}

// methodTriples is a Go method as the seed offers it: its title, path, type,
// language, receiver and package decide a qualified mention `Client.Close`;
// its body hash decides nothing.
func methodTriples(at, receiverAt time.Time) []message.Triple {
	return []message.Triple{
		tr(method, ast.DcTitle, "Close", at), tr(method, ast.CodePath, "natsclient/client.go", at),
		tr(method, ast.CodeType, "method", at), tr(method, ast.CodeLanguage, "golang", at),
		tr(method, ast.CodePackage, "natsclient", at), tr(method, ast.CodeReceiver, client, receiverAt),
		tr(method, "code.body.hash", "abc", at),
	}
}

// graphStub answers graph.query.prefix from states, under a lock the test
// shares.
type graphStub struct {
	mu     sync.Mutex
	states map[string]gtypes.EntityState
	// onList, when set, runs at the start of each listing page.
	onList func()
}

func newGraphStub() *graphStub {
	return &graphStub{states: map[string]gtypes.EntityState{}}
}

func (g *graphStub) set(id string, triples ...message.Triple) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.states[id] = gtypes.EntityState{ID: id, Triples: triples}
}

func (g *graphStub) RequestClassified(_ context.Context, subject string, raw []byte, _ time.Duration) ([]byte, error) {
	if subject != prefixlist.Subject {
		return nil, context.DeadlineExceeded
	}
	var req gtypes.PrefixQueryRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if g.onList != nil {
		g.onList()
	}
	g.mu.Lock()
	var out []gtypes.EntityState
	for id, s := range g.states {
		if strings.HasPrefix(id, req.Prefix+".") {
			out = append(out, s)
		}
	}
	g.mu.Unlock()
	return json.Marshal(gtypes.PrefixQueryResponse{Entities: out})
}

// TestAQualifiedMentionWaitsForItsReceiver: on a kept store the method already
// shows its title, path, type, language and package, but not yet the receiver
// the seed's write carries, so the entity is unseen; once the receiver applies
// it is seen. A
// statement that decides no link (the body hash) is never waited for.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestAQualifiedMentionWaitsForItsReceiver(t *testing.T) {
	var f Facts
	f.Record(method, methodTriples(seedAt, seedAt))
	f.Record(passage, []message.Triple{tr(passage, source.DocMention, "id//Client.Close", seedAt)})
	f.Seal()
	f.Record(client, []message.Triple{tr(client, ast.DcTitle, "Client", seedAt)})
	if f.Len() != 2 {
		t.Fatalf("recorded %d entities, want 2 (nothing after Seal)", f.Len())
	}
	g := newGraphStub()
	var pending []message.Triple // title, path, type, language, package; not yet the receiver
	for _, s := range methodTriples(seedAt, seedAt) {
		if s.Predicate != ast.CodeReceiver && s.Predicate != "code.body.hash" {
			pending = append(pending, s)
		}
	}
	g.set(method, pending...)
	g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
	if n, err := f.Unseen(context.Background(), g); err != nil || n != 1 {
		t.Fatalf("unseen = %d, %v; want 1 (the method's receiver is pending)", n, err)
	}
	fresh := methodTriples(seedAt, seedAt)
	g.set(method, fresh[:len(fresh)-1]...)
	if n, err := f.Unseen(context.Background(), g); err != nil || n != 0 {
		t.Fatalf("unseen = %d, %v; want 0 once the receiver applied", n, err)
	}
}

// harness runs Waiter.Run on a goroutine with a clock and a timer the test
// drives. The test changes the clock or the graph only while Run is parked on
// the timer.
type harness struct {
	sent chan graph.LifecycleRunRequest
	// parked reports each time Run waits on the timer.
	parked chan struct{}
	clock  atomic.Int64
	timer  chan time.Time
	cancel context.CancelFunc
	done   chan struct{}
	fail   *degraded.Condition
}

func runWaiter(t *testing.T, f *Facts, g *graphStub) *harness {
	t.Helper()
	h := &harness{sent: make(chan graph.LifecycleRunRequest, 8), parked: make(chan struct{}, 8), timer: make(chan time.Time),
		done: make(chan struct{}), fail: &degraded.Condition{}}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	w := Waiter{
		Facts: f, Client: g, Org: "acme", Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Failing: h.fail,
		Send: func(_ context.Context, req graph.LifecycleRunRequest) error {
			h.sent <- req
			return nil
		},
		Now: func() time.Time { return time.Unix(0, h.clock.Load()) },
		After: func(time.Duration) <-chan time.Time {
			h.parked <- struct{}{}
			return h.timer
		},
	}
	go func() {
		defer close(h.done)
		w.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

func seededFacts() *Facts {
	f := &Facts{}
	f.Record(passage, []message.Triple{tr(passage, source.DocMention, "id//Client.Close", seedAt)})
	f.Seal()
	return f
}

// TestAWriteAppliedLateIsWaitedFor: the passage's write is held past
// settlement, so no request is sent; released before the bound, the next
// listing sees it and exactly one links-only request carrying only the org is
// sent.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestAWriteAppliedLateIsWaitedFor(t *testing.T) {
	g := newGraphStub()
	h := runWaiter(t, seededFacts(), g)
	<-h.parked
	if len(h.sent) != 0 {
		t.Fatal("a request was sent before the passage was visible")
	}
	g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
	h.clock.Store(int64(29 * time.Minute))
	h.timer <- time.Time{}
	<-h.done
	if len(h.sent) != 1 {
		t.Fatalf("sent %d requests, want 1", len(h.sent))
	}
	if req := <-h.sent; req.Org != "acme" || !req.LinksOnly || req.Reason != "" || req.Systems != nil {
		t.Fatalf("request = %+v, want links-only carrying only the org", req)
	}
	if h.fail.Active() {
		t.Fatal("a visible seed degraded health")
	}
}

// TestAWriteHeldAcrossTheBoundIsReported: the passage is still not visible
// when the bound passes, so nothing is sent and health is degraded; the write
// applying afterwards changes neither.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestAWriteHeldAcrossTheBoundIsReported(t *testing.T) {
	g := newGraphStub()
	h := runWaiter(t, seededFacts(), g)
	<-h.parked
	h.clock.Store(int64(Bound))
	h.timer <- time.Time{}
	<-h.done
	g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
	if len(h.sent) != 0 || !h.fail.Active() {
		t.Fatalf("sent %d, degraded %v; want none sent and degraded", len(h.sent), h.fail.Active())
	}
}

// TestStopEndsTheWait: cancelling while the wait sleeps ends it with nothing
// sent and health untouched.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestStopEndsTheWait(t *testing.T) {
	g := newGraphStub()
	h := runWaiter(t, seededFacts(), g)
	<-h.parked
	h.cancel()
	<-h.done
	if len(h.sent) != 0 || h.fail.Active() {
		t.Fatalf("sent %d, degraded %v; want neither", len(h.sent), h.fail.Active())
	}
}

// TestACodeEntityAsOfferedIsSeenOnceStored: a code entity's statements carry
// no source or time; graph-ingest stores them with the envelope's. Recorded
// as offered, they are seen once stored so, and not before.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestACodeEntityAsOfferedIsSeenOnceStored(t *testing.T) {
	e := &ast.CodeEntity{ID: method, Name: "Close", Type: ast.TypeMethod, Path: "natsclient/client.go",
		Language: "golang", Package: "natsclient", Receiver: "Client"}
	offered := e.Triples()
	for _, s := range offered {
		if s.Source != "" || !s.Timestamp.IsZero() {
			t.Fatalf("fixture: an offered code statement carries %q at %v", s.Source, s.Timestamp)
		}
	}
	var f Facts
	f.Record(method, offered)
	f.Seal()
	g := newGraphStub()
	stored := make([]message.Triple, len(offered))
	for i, s := range offered {
		s.Source, s.Timestamp = "semsource", seedAt
		stored[i] = s
	}
	ctx := context.Background()
	if n, err := f.Unseen(ctx, g); err != nil || n != 1 {
		t.Fatalf("before the write applies: unseen %d, %v; want 1", n, err)
	}
	g.set(method, stored...)
	if n, err := f.Unseen(ctx, g); err != nil || n != 0 {
		t.Fatalf("stored as graph-ingest stores it: unseen %d, %v; want 0", n, err)
	}
}

// TestAFinishedWaitReleasesItsFacts: once the request is sent, the recorded
// facts are dropped and nothing more is recorded.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestAFinishedWaitReleasesItsFacts(t *testing.T) {
	var f Facts
	f.Record(method, methodTriples(seedAt, seedAt))
	f.Seal()
	g := newGraphStub()
	g.set(method, methodTriples(seedAt, seedAt)...)
	sent := 0
	Waiter{Facts: &f, Client: g, Org: "acme", Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Failing: &degraded.Condition{}, Send: func(context.Context, graph.LifecycleRunRequest) error { sent++; return nil },
	}.Run(context.Background())
	f.Record(method, methodTriples(seedAt, seedAt))
	if sent != 1 || f.Len() != 0 {
		t.Fatalf("sent %d, %d facts kept; want 1, 0", sent, f.Len())
	}
}

// TestASendFailingAcrossTheBoundSaysSo: everything is visible but every send
// fails; at the bound the condition names the send, not visibility.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestASendFailingAcrossTheBoundSaysSo(t *testing.T) {
	g := newGraphStub()
	g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
	var logs strings.Builder
	var clock atomic.Int64
	timer, parked := make(chan time.Time), make(chan struct{}, 1)
	fail := &degraded.Condition{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Waiter{Facts: seededFacts(), Client: g, Org: "acme", Logger: slog.New(slog.NewTextHandler(&logs, nil)), Failing: fail,
			Send: func(context.Context, graph.LifecycleRunRequest) error { return context.DeadlineExceeded },
			Now:  func() time.Time { return time.Unix(0, clock.Load()) },
			After: func(time.Duration) <-chan time.Time {
				parked <- struct{}{}
				return timer
			},
		}.Run(context.Background())
	}()
	<-parked
	clock.Store(int64(Bound))
	timer <- time.Time{}
	<-done
	if !fail.Active() || !strings.Contains(logs.String(), "request not sent") {
		t.Fatalf("degraded %v, log %q; want degraded naming the send", fail.Active(), logs.String())
	}
}

// TestARetainedMentionTheSeedRemovedKeepsThePassageUnseen: a store kept from
// an earlier seed holds mentions A and B; the new seed offers only A, or none.
// The passage is unseen until the stored mentions are exactly the offered
// ones, so the pass never links from the removed B.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestARetainedMentionTheSeedRemovedKeepsThePassageUnseen(t *testing.T) {
	const other = "acme.semsource.docs.web.chunk.q"
	var f Facts
	f.Record(passage, []message.Triple{{Subject: passage, Predicate: source.DocMention, Object: "id//A"}})
	f.Record(other, []message.Triple{{Subject: other, Predicate: dcTitle, Object: "Q"}})
	f.Seal()
	g := newGraphStub()
	g.set(passage, tr(passage, source.DocMention, "id//A", oldAt), tr(passage, source.DocMention, "id//B", oldAt))
	g.set(other, tr(other, dcTitle, "Q", oldAt), tr(other, source.DocMention, "id//B", oldAt))
	ctx := context.Background()
	if n, err := f.Unseen(ctx, g); err != nil || n != 2 {
		t.Fatalf("with B retained: unseen %d, %v; want 2", n, err)
	}
	g.set(passage, tr(passage, source.DocMention, "id//A", seedAt))
	g.set(other, tr(other, dcTitle, "Q", seedAt))
	if n, err := f.Unseen(ctx, g); err != nil || n != 0 {
		t.Fatalf("once the seed's writes replaced them: unseen %d, %v; want 0", n, err)
	}
}

// TestNothingIsSentPastTheBound: the passage first shows one second past the
// bound, and in a second run a listing that began before the bound ends past
// it showing the passage; neither run sends, and both report.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestNothingIsSentPastTheBound(t *testing.T) {
	t.Run("visible after the deadline", func(t *testing.T) {
		g := newGraphStub()
		h := runWaiter(t, seededFacts(), g)
		<-h.parked
		g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
		h.clock.Store(int64(Bound + time.Second))
		h.timer <- time.Time{}
		<-h.done
		if len(h.sent) != 0 || !h.fail.Active() {
			t.Fatalf("sent %d, degraded %v; want none sent and degraded", len(h.sent), h.fail.Active())
		}
	})
	t.Run("a listing that spans the deadline", func(t *testing.T) {
		g := newGraphStub()
		var h *harness
		var lists atomic.Int32
		g.onList = func() {
			if lists.Add(1) == 2 { // the second listing, after one sleep, ends past the bound
				h.clock.Store(int64(Bound + time.Second))
				g.mu.Lock()
				g.states[passage] = gtypes.EntityState{ID: passage, Triples: []message.Triple{tr(passage, source.DocMention, "id//Client.Close", seedAt)}}
				g.mu.Unlock()
			}
		}
		h = runWaiter(t, seededFacts(), g)
		<-h.parked
		h.clock.Store(int64(Bound - time.Second))
		h.timer <- time.Time{}
		<-h.done
		if len(h.sent) != 0 || !h.fail.Active() {
			t.Fatalf("sent %d, degraded %v; want none sent and degraded", len(h.sent), h.fail.Active())
		}
	})
}
