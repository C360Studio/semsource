package entitypub

import (
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
)

// TestHoldsSetsComparesEachCarriedSetExactly: a set the offer carries must
// hold exactly its values, from the offer's source; a set it does not carry,
// another source's statements, and predicates keep drops are not compared.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestHoldsSetsComparesEachCarriedSetExactly(t *testing.T) {
	const id = "acme.semsource.docs.web.chunk.p"
	st := func(p string, o any, src string) message.Triple {
		return message.Triple{Subject: id, Predicate: p, Object: o, Source: src}
	}
	keep := func(p string) bool { return p != "body" }
	offered := []message.Triple{{Subject: id, Predicate: "mention", Object: "A"}, {Subject: id, Predicate: "title", Object: "P"}}
	cases := []struct {
		name   string
		stored []message.Triple
		want   bool
	}{
		{"exact", []message.Triple{st("mention", "A", "semsource"), st("title", "P", "semsource")}, true},
		{"a retained extra value", []message.Triple{st("mention", "A", "semsource"), st("mention", "B", "semsource"), st("title", "P", "semsource")}, false},
		{"a value missing", []message.Triple{st("title", "P", "semsource")}, false},
		{"an uncarried set kept", []message.Triple{st("mention", "A", "semsource"), st("title", "P", "semsource"), st("other", "X", "semsource")}, true},
		{"another source's value", []message.Triple{st("mention", "A", "semsource"), st("mention", "Z", "peer"), st("title", "P", "semsource")}, true},
		{"a dropped predicate", []message.Triple{st("mention", "A", "semsource"), st("title", "P", "semsource"), st("body", "b", "semsource")}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HoldsSets(&gtypes.EntityState{ID: id, Triples: tc.stored}, offered, keep); got != tc.want {
				t.Fatalf("HoldsSets = %v, want %v", got, tc.want)
			}
		})
	}
	if HoldsSets(nil, offered, keep) {
		t.Fatal("an entity not stored holds its offer")
	}
}
