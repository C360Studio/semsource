package objectstoresource

import (
	"errors"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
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

	// A later change is sent at once, and its check waits one interval.
	f.store.remove("reports/b.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/a.md", "reports/b.md")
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
