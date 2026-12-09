package supersession

import (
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
