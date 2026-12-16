package entityid_test

import (
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
)

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestUnderSystemGivesTheIDBuildStores(t *testing.T) {
	// "acme.semsource." + system + ".golang.method." leaves 222 bytes for the
	// instance under "svc1" and 186 under the 40-byte system.
	const short = "svc1"
	long := strings.Repeat("s", 40)
	at := func(system, instance string) string {
		return "acme.semsource." + system + ".golang.method." + instance
	}
	d := func(n int) string { return strings.Repeat("d", n) }

	for _, tt := range []struct {
		name      string
		full      string // the symbol's whole instance
		title     string
		stored    string // the instance under short, literal
		wantWhole string // "" when only its difference from the stored ID matters
		wantCut   string
	}{
		{name: "fits under both", full: "a-go-T-Get", title: "Get", stored: "a-go-T-Get", wantWhole: "a-go-T-Get"},
		{name: "fits exactly", full: d(182) + "-Get", title: "Get", stored: d(182) + "-Get", wantWhole: d(182) + "-Get"},
		{name: "one byte over: cut now", full: d(183) + "-Get", title: "Get", stored: d(183) + "-Get", wantWhole: d(177) + "-c9b25544"},
		{name: "cut before, cut further", full: d(230) + "-Get", title: "Get", stored: d(213) + "-c884a9e8", wantCut: d(177) + "-c884a9e8"},
		{name: "cut before and trimmed", full: d(174) + "____" + d(60), title: "Get", stored: d(174) + "____" + d(35) + "-151e38ce", wantCut: d(174) + "-151e38ce"},
		// Whole instances that end in eight hex digits: the hash is the title's.
		{name: "a title that is all hash", full: d(180) + "-B-09fc9608", title: "$", stored: d(180) + "-B-09fc9608"},
		{name: "an altered title", full: d(180) + "-B-get-bf5faa53", title: "_get", stored: d(180) + "-B-get-bf5faa53"},
		{name: "a title that reads as a hash", full: d(180) + "-B-deadbeef", title: "deadbeef", stored: d(180) + "-B-deadbeef"},
		{name: "a title altered with its ending", full: d(180) + "-B-static-2d1913f2", title: "$", stored: d(180) + "-B-static-2d1913f2"},
		{name: "a setter's", full: d(180) + "-B-connection-setter-9aea0b78", title: "_connection", stored: d(180) + "-B-connection-setter-9aea0b78"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id := entityid.Build("acme", "semsource", short, "golang", "method", tt.full)
			if id != at(short, tt.stored) {
				t.Fatalf("fixture: stored ID = %s", id)
			}
			want := entityid.Build("acme", "semsource", long, "golang", "method", tt.full)
			whole, cut := entityid.UnderSystem(id, tt.title, long)
			if tt.wantWhole != "" && whole != at(long, tt.wantWhole) {
				t.Errorf("whole = %s, want %s", whole, at(long, tt.wantWhole))
			}
			if tt.wantCut == "" {
				if whole != want || cut != "" {
					t.Errorf("= %s, %q, want only what Build stores, %s", whole, cut, want)
				}
			} else if cut != at(long, tt.wantCut) || cut != want {
				t.Errorf("cut = %s, want what Build stores, %s", cut, want)
			}
		})
	}
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestUnderSystemRefusesAMalformedID(t *testing.T) {
	if whole, cut := entityid.UnderSystem("acme.semsource.svc", "Get", "svc2"); whole != "" || cut != "" {
		t.Fatalf("= %q, %q, want nothing", whole, cut)
	}
}

// spec: version-change-detection / A version diff compares a symbol only with itself
func TestEndsInHash(t *testing.T) {
	for instance, want := range map[string]bool{
		"a-go-09fc9608": true, "09fc9608": true, "-09fc9608": true,
		"a-go-Get": false, "a-go-get-0a1b2c": false, "a-go-x09fc9608": false, "a-go-09FC9608": false, "9fc9608": false, "": false,
	} {
		if got := entityid.EndsInHash(instance); got != want {
			t.Errorf("EndsInHash(%q) = %v, want %v", instance, got, want)
		}
	}
}
