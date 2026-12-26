package objectstoresource

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler/objectstore"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// These tests drive the confirmation check (#496) through the retraction
// fixture: the staleness pass is faked by what the scripted graph listing
// shows after an accepted request, so "the pass did not mark it" is a listing
// that still shows the document unmarked. The default poll interval (one
// minute) is the unit of every wait.

// marked is f.owned(key) carrying a staleness marker with reason.
func (f *retractFixture) marked(key, reason string) gtypes.EntityState {
	d := f.doc(key, f.c.owner())
	d.Triples = append(d.Triples, message.Triple{Subject: d.ID, Predicate: source.EntityLifecycleStale, Object: reason})
	return d
}

// noTimerArmed fails if the sender has armed a timer the test did not take.
func (f *retractFixture) noTimerArmed() {
	f.t.Helper()
	select {
	case d := <-f.afterCalls:
		f.t.Fatalf("the sender armed a timer (%v) after the graph agreed", d)
	default:
	}
}

// awaitSettled waits until the sender waits for a change with nothing owed
// and no timer armed; a sender that instead sends again blocks on the send
// and never gets there.
func (f *retractFixture) awaitSettled(idle <-chan struct{}) {
	f.t.Helper()
	select {
	case <-idle:
	case <-time.After(10 * time.Second):
		f.t.Fatal("the sender did not settle: it sent again or armed a timer")
	}
	f.noSendPending()
	f.noTimerArmed()
}

// watchIdle installs the sender's idle hook; call before start.
func (f *retractFixture) watchIdle() <-chan struct{} {
	idle := make(chan struct{}, 16)
	f.c.idle = func() { idle <- struct{}{} }
	return idle
}

// startWithGone seeds keys, starts the sender, and deletes gone, leaving the
// request naming gone accepted and its first check armed.
func (f *retractFixture) startWithGone(keys, gone []string) <-chan struct{} {
	f.t.Helper()
	idle := f.watchIdle()
	f.put(keys...)
	f.pass()
	f.lister.script(listerReply{docs: f.owned(keys...)})
	f.start()
	assertAbsent(f.t, f.nextSend())
	f.reply(nil)
	for _, k := range gone {
		f.store.remove(k)
	}
	f.pass()
	assertAbsent(f.t, f.nextSend(), gone...)
	f.reply(nil)
	if d := f.awaitRetry(); d != time.Minute {
		f.t.Fatalf("first check waits %v, want one poll interval", d)
	}
	// The start-up request named nothing, so the sender settled once after
	// it; that signal is spent here.
	select {
	case <-idle:
	case <-time.After(10 * time.Second):
		f.t.Fatal("the sender did not settle after the start-up request")
	}
	return idle
}

// spec: object-store-source / A retraction is sent again until the graph shows it
func TestConfirm_APassThatMissedTheDocumentIsFollowedByAnotherRequest(t *testing.T) {
	f := newRetractFixture(t)
	idle := f.startWithGone([]string{"reports/a.md", "reports/b.md", "reports/c.md"}, []string{"reports/a.md"})

	// The accepted pass did not mark a: no deletion, no restart, only the
	// check's timer. main sent nothing more here.
	f.lister.script(listerReply{docs: f.owned("reports/a.md", "reports/b.md", "reports/c.md")})
	f.tick()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	if d := f.awaitRetry(); d != 2*time.Minute {
		t.Fatalf("second check waits %v, want two poll intervals", d)
	}

	// The second pass marked it: checking stops.
	f.lister.script(listerReply{docs: append(f.owned("reports/b.md", "reports/c.md"),
		f.marked("reports/a.md", graph.LifecycleReasonFileDeleted))})
	f.tick()
	f.awaitSettled(idle)

	// A later change is sent at once, naming only itself (#891), and its
	// check waits one interval.
	f.store.remove("reports/b.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/b.md")
	f.reply(nil)
	if d := f.awaitRetry(); d != time.Minute {
		t.Fatalf("a change's check waits %v, want one poll interval again", d)
	}
	if got := f.lister.callCount(); got != 1 {
		t.Errorf("listings since the last scripting = %d, want 1 (the one check)", got)
	}
}

// spec: object-store-source / A retraction is sent again until the graph shows it
func TestConfirm_ChecksBackOffToSixteenIntervals(t *testing.T) {
	f := newRetractFixture(t)
	f.startWithGone([]string{"reports/a.md", "reports/b.md"}, []string{"reports/a.md"})
	f.lister.script(listerReply{docs: f.owned("reports/a.md", "reports/b.md")})

	for _, want := range []time.Duration{2, 4, 8, 16, 16, 16} {
		f.tick()
		assertAbsent(t, f.nextSend(), "reports/a.md")
		f.reply(nil)
		if d := f.awaitRetry(); d != want*time.Minute {
			t.Fatalf("check waits %v, want %d poll intervals", d, want)
		}
	}
	if got := f.maxIn.Load(); got != 1 {
		t.Errorf("requests in flight at once = %d, want 1", got)
	}

	// A poll that changes the set while a check lists restarts the wait:
	// the check still resends, and the request carries the new set.
	inCall, resume := make(chan struct{}), make(chan struct{})
	f.lister.hook(func() { inCall <- struct{}{}; <-resume })
	f.tick()
	select {
	case <-inCall:
	case <-time.After(10 * time.Second):
		t.Fatal("the check did not list")
	}
	f.store.remove("reports/b.md")
	f.pass()
	close(resume)
	assertAbsent(t, f.nextSend(), "reports/a.md", "reports/b.md")
	f.reply(nil)
	if d := f.awaitRetry(); d != time.Minute {
		t.Fatalf("check after a change during a check waits %v, want one poll interval", d)
	}
}

// spec: object-store-source / A retraction is sent again until the graph shows it
func TestConfirm_AbsentMarkedOrForeignDocumentsConfirm(t *testing.T) {
	f := newRetractFixture(t)
	keys := []string{"reports/a.md", "reports/b.md", "reports/c.md", "reports/d.md"}
	idle := f.startWithGone(keys, keys[:3])

	// a has no document; b is marked with another reason; c's document at
	// that ID is another bucket's (#286), unmarked.
	f.lister.script(listerReply{docs: []gtypes.EntityState{
		f.marked("reports/b.md", graph.LifecycleReasonPathMissing),
		f.doc("reports/c.md", graph.LifecycleOwner("objectstore-2", "other")),
		f.doc("reports/d.md", f.c.owner()),
	}})
	f.tick()
	f.awaitSettled(idle)
}

// spec: object-store-source / A retraction is sent again until the graph shows it
func TestConfirm_AFailedOrTruncatedCheckSendsNothing(t *testing.T) {
	f := newRetractFixture(t)
	idle := f.startWithGone([]string{"reports/a.md", "reports/b.md"}, []string{"reports/a.md"})
	f.c.reconcileLimit = 1
	f.lister.script(
		listerReply{err: errors.New("no responders")},
		listerReply{docs: f.owned("reports/a.md", "reports/b.md")}, // two documents past a budget of one
		listerReply{docs: f.owned("reports/a.md")},
		listerReply{err: errors.New("no responders")},
		listerReply{docs: []gtypes.EntityState{f.marked("reports/a.md", graph.LifecycleReasonFileDeleted)}},
	)

	// Failed checks back off like unconfirmed ones.
	f.tick()
	if d := f.awaitRetry(); d != 2*time.Minute {
		t.Fatalf("check after a failed listing waits %v, want two poll intervals", d)
	}
	f.noSendPending()
	if !f.c.graphReadFailing.Active() {
		t.Error("a failed check listing was not reported")
	}

	f.tick()
	if d := f.awaitRetry(); d != 4*time.Minute {
		t.Fatalf("check after a truncated listing waits %v, want four poll intervals", d)
	}
	f.noSendPending()

	f.tick()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	if f.c.graphReadFailing.Active() {
		t.Error("a successful check listing did not clear the report")
	}

	// A failed check followed by one that sees the mark ends with nothing
	// owed: the failure did not leave a resend behind.
	if d := f.awaitRetry(); d != 8*time.Minute {
		t.Fatalf("check after a resend waits %v, want eight poll intervals", d)
	}
	f.tick()
	if d := f.awaitRetry(); d != 16*time.Minute {
		t.Fatalf("check after a failed listing waits %v, want sixteen poll intervals", d)
	}
	f.noSendPending()
	f.tick()
	f.awaitSettled(idle)
}

// markedAll is every key's owned document marked file_deleted.
func (f *retractFixture) markedAll(keys []string) []gtypes.EntityState {
	out := make([]gtypes.EntityState, 0, len(keys))
	for _, k := range keys {
		out = append(out, f.marked(k, graph.LifecycleReasonFileDeleted))
	}
	return out
}

// startWithBulkDeletion ingests n keys, starts the sender, and deletes them
// all in one poll, returning the keys and the first request (not yet
// answered).
func (f *retractFixture) startWithBulkDeletion(n int) ([]string, graph.LifecycleRunRequest) {
	f.t.Helper()
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("reports/r%04d.md", i)
	}
	f.put(keys...)
	f.pass()
	f.lister.script(listerReply{docs: f.owned(keys...)})
	f.start()
	assertAbsent(f.t, f.nextSend())
	f.reply(nil)
	for _, k := range keys {
		f.store.remove(k)
	}
	f.pass()
	return keys, f.nextSend()
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestConfirm_ABulkDeletionIsSentInParts(t *testing.T) {
	f := newRetractFixture(t)
	idle := f.watchIdle()
	keys, req := f.startWithBulkDeletion(5000)

	// 2,000 a request, in key order, each part after the last one is seen.
	for _, part := range [][2]int{{0, 2000}, {2000, 4000}, {4000, 5000}} {
		assertAbsent(t, req, keys[part[0]:part[1]]...)
		f.reply(nil)
		if d := f.awaitRetry(); d != time.Minute {
			t.Fatalf("check after part %v waits %v, want one poll interval", part, d)
		}
		f.lister.script(listerReply{docs: f.markedAll(keys[:part[1]])})
		for len(idle) > 0 {
			<-idle // the start-up request's settle, spent
		}
		f.tick()
		if part[1] < len(keys) {
			req = f.nextSend()
		}
	}
	// Nothing is left: no fourth request, no timer.
	f.awaitSettled(idle)
	if got := f.maxIn.Load(); got != 1 {
		t.Errorf("requests in flight at once = %d, want 1", got)
	}
}

// TestConfirm_ABusyBucketDrainsWhileChangesContinue: one more object expires
// before every check is due, sorting after the bulk deletion. A change must
// not postpone or cancel the pending check, or the first 2,000 keys would be
// sent forever and the rest never (judge ruling on PR #896).
//
// spec: object-store-source / A retraction is sent again until the graph shows it
func TestConfirm_ABusyBucketDrainsWhileChangesContinue(t *testing.T) {
	f := newRetractFixture(t)
	// Each timer gets its own channel, so the test fires the check's own
	// deadline: a sender that re-armed the check on a change would leave that
	// channel unwatched and never check.
	armed := make(chan chan time.Time, 16)
	f.c.after = func(d time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		f.afterCalls <- d
		armed <- ch
		return ch
	}
	nextTimer := func() chan time.Time {
		t.Helper()
		select {
		case ch := <-armed:
			return ch
		case <-time.After(10 * time.Second):
			t.Fatal("the sender armed no timer")
			return nil
		}
	}
	late := []string{"reports/z1.md", "reports/z2.md", "reports/z3.md", "reports/z4.md"}
	f.put(late...)
	keys, req := f.startWithBulkDeletion(5000)

	var sentOriginal []string
	var expired []string
	for i := 0; ; i++ {
		f.reply(nil)
		if d := f.awaitRetry(); d != time.Minute {
			t.Fatalf("round %d: check waits %v, want one poll interval", i, d)
		}
		check := nextTimer()
		for _, k := range req.Absent {
			if !strings.HasPrefix(k, "reports/z") {
				sentOriginal = append(sentOriginal, k)
			}
		}
		// The pass marks everything named so far; then, before the check
		// is due, the next late object expires.
		f.lister.script(listerReply{docs: f.markedAll(append(slices.Clone(sentOriginal), expired...))})
		listings := f.lister.callCount()
		expired = append(expired, late[i])
		f.store.remove(late[i])
		f.pass()
		f.awaitRetry() // the change may bring the check forward, never later
		nextTimer()    // that earlier timer is never fired here
		f.noSendPending()
		check <- time.Now() // the check's own deadline
		req = f.nextSend()
		if got := f.lister.callCount(); got != listings+1 {
			t.Fatalf("round %d: the tick ran %d listings, want the one pending check", i, got-listings)
		}
		if len(sentOriginal) == len(keys) {
			break
		}
		if i == len(late)-1 {
			t.Fatalf("after %d rounds only %d of %d originals were sent", i+1, len(sentOriginal), len(keys))
		}
	}
	if !slices.Equal(sentOriginal, keys) {
		t.Fatalf("originals were sent out of order or repeated (%d sent)", len(sentOriginal))
	}
	// The last request carries only late expiries, the originals all retired.
	for _, k := range req.Absent {
		if !strings.HasPrefix(k, "reports/z") {
			t.Fatalf("an original key %s was named again after the graph showed it marked", k)
		}
	}
	f.reply(nil)
}

// TestOwnedDocs_OnlyFileMarkersCountAsClearable: file_deleted and path_missing
// are the markers a present judgement clears, so they alone make a listed
// document owe a clear, or a restored one held gone (#891 D3, review round 1).
// Any marker confirms a mark; another bucket's document is not this source's.
//
// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestOwnedDocs_OnlyFileMarkersCountAsClearable(t *testing.T) {
	f := newRetractFixture(t)
	docs := ownedDocs([]gtypes.EntityState{
		f.marked("reports/fd.md", graph.LifecycleReasonFileDeleted),
		f.marked("reports/pm.md", graph.LifecycleReasonPathMissing),
		f.marked("reports/sr.md", graph.LifecycleReasonSourceRemoved),
		f.doc("reports/live.md", f.c.owner()),
		f.doc("reports/other.md", graph.LifecycleOwner("objectstore-2", "other")),
	}, f.c.owner())

	want := map[string]objectstore.DocState{
		"reports/fd.md":   {Marked: true, FileMarked: true},
		"reports/pm.md":   {Marked: true, FileMarked: true},
		"reports/sr.md":   {Marked: true},
		"reports/live.md": {},
	}
	if len(docs) != len(want) {
		t.Fatalf("ownedDocs = %v, want %v", docs, want)
	}
	for key, state := range want {
		if got, ok := docs[key]; !ok || got != state {
			t.Errorf("%s = %+v (%v), want %+v", key, got, ok, state)
		}
	}
}
