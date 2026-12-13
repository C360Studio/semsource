// Package linkvis is how a source indexed once asks for its doc-to-code links
// (one-shot-relationship-links D4). Publisher settlement only means the stream
// accepted every write; graph-ingest applies them later. So a frozen source
// records, while it seeds, the statements each offered entity carries that
// decide a link (doclink.IsLinkPredicate), and after settlement lists its own
// systems until the graph holds exactly each set of them it offered, per
// subject, predicate and source (entitypub.HoldsSets). Only then does it send one links-only
// lifecycle request, whose pass therefore covers the seed's graph-applied
// facts. If that takes longer than the bound, it reports and sends nothing.
//
// Handlers publish these statements without a timestamp, so the evidence is
// equal content: on a store kept across a restart, an earlier write of the same
// statement counts. It decides the same link, so the pass is still covered.
package linkvis

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/source/doclink"
)

// Bounds of the wait (one-shot-relationship-links D5): the listing is retried
// every RetryWait until Bound after settlement.
const (
	RetryWait = 30 * time.Second
	Bound     = 30 * time.Minute
	// SendTimeout bounds one links-only request round trip; the reply means
	// queued, not linked.
	SendTimeout = 30 * time.Second
)

// Facts is what a frozen seed offered that decides links: per entity ID, its
// link statements. The zero value records; a nil *Facts records nothing.
type Facts struct {
	mu     sync.Mutex
	sealed bool
	want   map[string][]message.Triple
	// state is the source's links request as its status reports it
	// (doc-links-status D2); empty means awaiting.
	state string
}

// State is the source's links request for its status report: awaiting until
// the request is accepted, then requested, or gave_up once settlement failed
// or the wait ran out. A nil *Facts (a watched source) reports "".
func (f *Facts) State() string {
	if f == nil {
		return ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == "" {
		return graph.LinksAwaiting
	}
	return f.state
}

// settle records the request's outcome and reports the change.
func (w Waiter) settle(state string) {
	w.Facts.mu.Lock()
	w.Facts.state = state
	w.Facts.mu.Unlock()
	if w.Changed != nil {
		w.Changed()
	}
}

// Record keeps id's link statements from triples, a payload being sent; a
// later record of the same ID replaces it, as the later write does. Nothing is
// recorded once sealed.
func (f *Facts) Record(id string, triples []message.Triple) {
	if f == nil {
		return
	}
	var keep []message.Triple
	for _, t := range triples {
		if doclink.IsLinkPredicate(t.Predicate) {
			keep = append(keep, t)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sealed || len(keep) == 0 {
		return
	}
	if f.want == nil {
		f.want = make(map[string][]message.Triple)
	}
	f.want[id] = keep
}

// release drops the recorded facts, keeping the seal, once a wait is over.
func (f *Facts) release() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sealed, f.want = true, nil
}

// Seal ends recording: the seed is over.
func (f *Facts) Seal() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.sealed = true
	f.mu.Unlock()
}

// Len is how many entities are recorded.
func (f *Facts) Len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.want)
}

// Unseen lists each system holding a recorded entity and returns how many
// recorded entities the listing does not show holding each link statement set
// they carry exactly: each offered value, and none a kept store retained in
// that set. A set the seed no longer carries is kept by graph-ingest and is not
// compared. A listing can leave out a key overwritten while it runs, so an
// entity it does not show is unseen, never absent.
func (f *Facts) Unseen(ctx context.Context, client prefixlist.Client) (int, error) {
	f.mu.Lock()
	want := f.want
	f.mu.Unlock()
	systems := map[string]bool{}
	for id := range want {
		if p := systemPrefix(id); p != "" {
			systems[p] = true
		}
	}
	stored := make(map[string]*gtypes.EntityState, len(want))
	for prefix := range systems {
		listed, _, err := prefixlist.All(ctx, client, gtypes.PrefixQueryRequest{Prefix: prefix}, prefix,
			func(id string) (bool, error) { return strings.HasPrefix(id, prefix+"."), nil }, 0)
		if err != nil {
			return len(want), fmt.Errorf("list %s: %w", prefix, err)
		}
		for i := range listed {
			if _, ok := want[listed[i].ID]; ok {
				stored[listed[i].ID] = &listed[i]
			}
		}
	}
	unseen := 0
	for id, desired := range want {
		if !entitypub.HoldsSets(stored[id], desired, doclink.IsLinkPredicate) {
			unseen++
		}
	}
	return unseen, nil
}

// systemPrefix is an entity ID's org.platform.system, or "" when it has fewer
// than four segments.
func systemPrefix(id string) string {
	parts := strings.SplitN(id, ".", 4)
	if len(parts) < 4 {
		return ""
	}
	return strings.Join(parts[:3], ".")
}

// Waiter runs one frozen source's wait and request.
type Waiter struct {
	Facts  *Facts
	Client prefixlist.Client
	Org    string
	// Send sends the links-only request.
	Send    func(context.Context, graph.LifecycleRunRequest) error
	Logger  *slog.Logger
	Failing *degraded.Condition
	// Now and After are the wait's clock and timer; nil means time.Now and
	// time.After.
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
	// Changed, when set, runs after Facts.State changes, so the source can
	// publish its status at once rather than on its next tick.
	Changed func()
}

// Run lists until every recorded fact is visible, then sends one links-only
// request, retrying a failed listing or send every RetryWait. Its deadline is
// Bound after Run began and holds across sleeps, listings and sends: a
// listing runs under the time left and one still paging at the deadline ends
// there, a listing that ends past it sends nothing, and a send never outlives
// it. At the deadline Run enters Failing, logging how many entities are still
// unseen, sends nothing, and reports gave_up. When ctx ends (Stop) it returns,
// reporting nothing.
func (w Waiter) Run(ctx context.Context) {
	now, after := w.Now, w.After
	if now == nil {
		now = time.Now
	}
	if after == nil {
		after = time.After
	}
	deadline := now().Add(Bound)
	// The facts are needed only until the request is sent or the wait ends.
	defer w.Facts.release()
	var (
		unseen  int
		err     error
		visible bool
	)
	for left := Bound; left > 0; left = deadline.Sub(now()) {
		listCtx, cancel := context.WithTimeout(ctx, left)
		unseen, err = w.Facts.Unseen(listCtx, w.Client)
		cut := listCtx.Err() != nil
		cancel()
		if ctx.Err() != nil {
			return
		}
		if cut {
			break // the deadline passed with the listing still running
		}
		visible = err == nil && unseen == 0
		if left = deadline.Sub(now()); visible && left > 0 {
			sendCtx, cancel := context.WithTimeout(ctx, min(SendTimeout, left))
			err = w.Send(sendCtx, graph.LinksOnlyRequest(w.Org))
			cancel()
			if err == nil {
				w.Logger.Info("seed visible in the graph; links-only lifecycle pass requested",
					"entities", w.Facts.Len())
				w.settle(graph.LinksRequested)
				return
			}
			if ctx.Err() != nil {
				return
			}
		}
		if left = deadline.Sub(now()); left <= 0 {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-after(min(RetryWait, left)):
		}
	}
	msg := "seed not visible in the graph within its bound — its doc-to-code links stay unwritten"
	if visible {
		msg = "links-only lifecycle request not sent within its bound — doc-to-code links stay unwritten"
	}
	w.Failing.Enter(w.Logger, msg, "unseen", unseen, "entities", w.Facts.Len(), "bound", Bound, "error", err)
	w.settle(graph.LinksGaveUp)
}

// AfterSettled runs w once settle (the publisher's WaitSettled) reports every
// entity the seed handed it published or failed, unless ctx ends first. Seal
// the facts before: the seed is over.
func (w Waiter) AfterSettled(ctx context.Context, settle func(context.Context) error) {
	err := settle(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		// The seed's writes are not known to be published, so no request can
		// cover them: the source reports it gave up (doc-links-status D3).
		w.Logger.Warn("seed did not settle — its doc-to-code links stay unwritten", "error", err)
		w.settle(graph.LinksGaveUp)
		return
	}
	w.Run(ctx)
}
