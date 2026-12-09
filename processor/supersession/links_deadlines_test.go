package supersession

import (
	"slices"
	"testing"
	"time"
)

// TestLinksDueKeepsEachAdmissionsDeadline: admissions in different grains
// keep their own deadlines; admissions in one grain share an entry with the
// later deadline; a pass is bounded by the latest deadline; expiry removes
// only what is due, and cover only what a pass served.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksDueKeepsEachAdmissionsDeadline(t *testing.T) {
	var d linksDue
	base := time.Unix(1000, 0)
	accept := func() (bool, error) { return false, nil }
	for _, at := range []time.Duration{0, 300 * time.Millisecond, 10 * time.Second, 20 * time.Second} {
		if _, err := d.admit(base.Add(at), accept); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(d.entries); n != 3 {
		t.Fatalf("%d entries, want 3: the first two share a grain", n)
	}
	if got := d.entries[0].deadline; !got.Equal(base.Add(300 * time.Millisecond)) {
		t.Fatalf("shared entry deadline %v, want the later one", got)
	}
	if covers, last := d.forPass(); covers != 4 || !last.Equal(base.Add(20*time.Second)) {
		t.Fatalf("forPass = %d, %v; want 4 and the latest deadline", covers, last)
	}
	reports := 0
	if n := d.expire(base.Add(10*time.Second), func() { reports++ }); n != 2 || reports != 1 {
		t.Fatalf("expire = %d, reports %d; want the first two entries, reported once", n, reports)
	}
	if got := d.earliest(); !got.Equal(base.Add(20 * time.Second)) {
		t.Fatalf("earliest after expiry %v, want the last admission's", got)
	}
	d.cover(3, func() {})
	if !d.pending() {
		t.Fatal("a cover up to 3 removed admission 4")
	}
	d.cover(4, func() {})
	if d.pending() {
		t.Fatal("a cover up to 4 left an admission")
	}
}

// TestATerminalFailureSettlesOnlyItsOwnAdmissions: a pass that failed for
// good settles the admissions it covered, but not those an outstanding retry
// holds or those admitted after its dequeue.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestATerminalFailureSettlesOnlyItsOwnAdmissions(t *testing.T) {
	var d linksDue
	base := time.Unix(1000, 0)
	accept := func() (bool, error) { return false, nil }
	for i := range 4 {
		if _, err := d.admit(base.Add(time.Duration(i)*10*time.Second), accept); err != nil {
			t.Fatal(err)
		}
	}
	done := d.retrying(1) // admission 1's pass failed and its retry waits
	reports := 0
	d.failed(3, func() { reports++ }) // a later pass, dequeued at 3, failed for good
	var left []uint64
	for _, a := range d.entries {
		left = append(left, a.seq)
	}
	if reports != 1 || !slices.Equal(left, []uint64{1, 4}) {
		t.Fatalf("reports %d, left %v; want 1 report, the retry's admission 1 and the later 4", reports, left)
	}
	done()
	d.failed(4, func() {})
	if d.pending() {
		t.Fatal("with no retry outstanding, a terminal failure up to 4 left an admission")
	}
}
