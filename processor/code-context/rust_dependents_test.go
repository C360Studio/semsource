package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// The requirement's three texts, copied as literal oracles.
const (
	wantRustCallable = "This index links a Rust function only to calls whose path names it: f(), module::f(), Type::f(), " +
		"Self::f(), and self.m() on a method of the type itself. It never links a call on any other value, a trait method, a " +
		"function used as a value, a call inside a macro other than the standard assertion and printing macros, or a call from " +
		"another repository (#800). On a type with type parameters it also omits a method whose name another impl " +
		"block or a trait may give (#822)."
	wantRustType = "This index links a Rust type or trait only to its impl blocks. It never links a derive, a field, " +
		"parameter or return type, a supertrait, a use inside a body, or a use from another repository (#800)."
	wantRustOther = "This index links no use of this kind of Rust symbol (#800)."
)

// TestImpactDependentsRustSeedsCarryNotes: every Rust kind's note is its
// requirement text, beside complete false, through code_impact and on a failed
// read.
// spec: fusion-gateway / Rust dependents disclose what the index omits
func TestImpactDependentsRustSeedsCarryNotes(t *testing.T) {
	for kind, want := range map[string]string{
		"function": wantRustCallable, "method": wantRustCallable,
		"struct": wantRustType, "enum": wantRustType, "trait": wantRustType, "type": wantRustType,
		"impl": wantRustOther, "module": wantRustOther, "const": wantRustOther, "var": wantRustOther, "file": wantRustOther,
	} {
		t.Run(kind, func(t *testing.T) {
			seed := depPrefix + "github-com-acme-embed.rust." + kind + ".src-main-rs-Queue"
			user := depPrefix + "github-com-acme-embed.rust.impl.src-main-rs-Queue-Drain"
			g := fusiontest.NewMemGraph()
			g.AddEntity(seed, map[string]any{ast.DcTitle: "Queue", ast.CodeType: kind, ast.CodePath: "src/main.rs"})
			g.AddEntity(user, map[string]any{ast.DcTitle: "impl Drain for Queue", ast.CodeType: "impl", ast.CodePath: "src/main.rs"})
			if kind == "struct" {
				g.AddEdge(user, ast.CodeReferences, seed)
			}
			g.SetResolve("Queue", seed)

			c := newTestComponent("code", g, fusiontest.NewMemStore())
			var got struct {
				Dependents map[string]dependents `json:"dependents"`
			}
			if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"Queue","dependents":{}}`)), &got); err != nil {
				t.Fatal(err)
			}
			d := got.Dependents[seed]
			if d.Complete || d.Note != want {
				t.Errorf("complete %v, note %q", d.Complete, d.Note)
			}
			if kind == "struct" && (len(d.Entries) != 1 || d.Entries[0].Role != "referenced_by" || d.Entries[0].Kind != "impl") {
				t.Errorf("entries = %+v, want the impl block under referenced_by", d.Entries)
			}

			ig := &incomingGraph{MemGraph: g, seed: seed, err: errors.New("timeout")}
			resp := fusion.Response{Nodes: []fusion.Node{{Name: "Queue", Handle: seed}}}
			failed := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[seed]
			raw, _ := json.Marshal(failed)
			var wire dependents
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Complete || wire.Note != wantReadFailed+" "+want {
				t.Errorf("failed read: complete %v, note %q", wire.Complete, wire.Note)
			}
		})
	}
}
