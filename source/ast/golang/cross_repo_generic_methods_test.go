package golang

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/source/ast"
)

// genericEngine declares methods on generic types, beside a plain control.
var genericEngine = map[string]string{
	"go.mod": "module example.org/engine\n\ngo 1.22\n",
	"view/view.go": `package view

type View[T any] struct{}

func (*View[T]) Get() (v T) { return v }

func (View[T]) Len() int { return 0 }

type Pair[K comparable, V any] struct{}

func (*Pair[K, V]) Get() (v V) { return v }

type IntView = View[int]

type Wrapped struct{ *View[int] }

type Plain struct{}

func (*Plain) Get() int { return 0 }
`,
	// The method sits in another file than its type.
	"view/more.go": "package view\n\nfunc (*View[_]) Run() {}\n",
	// Declared only under a constraint that holds in every build we run.
	"view/tagged.go": "//go:build !neverset\n\npackage view\n\nfunc (*View[T]) Tagged() {}\n",
	// One build sees one declaration; the index cannot tell which.
	"view/twice_a.go": "//go:build !neverset\n\npackage view\n\nfunc (*View[T]) Twice() {}\n",
	"view/twice_b.go": "//go:build neverset\n\npackage view\n\nfunc (*View[T]) Twice() {}\n",
}

const genericConsumer = `package use

import "example.org/engine/view"

type Holder struct{ *view.View[string] }

func Control(v *view.Plain) int { return v.Get() }

func Generic(v *view.View[int]) int { return v.Get() }

func ValueReceiver(v view.View[int]) int { return v.Len() }

func OtherFile(v *view.View[int]) { v.Run() }

func TwoParams(v *view.Pair[string, int]) int { return v.Get() }

func Aliased(v *view.IntView) int { return v.Get() }

func PromotedThere(v view.Wrapped) int { return v.Get() }

func PromotedHere(h Holder) string { return h.Get() }

func InGeneric[T any](v *view.View[T]) T { return v.Get() }

func MethodValue(v *view.View[int]) func() int { return v.Get }

func MethodExpr() func(*view.View[int]) int { return (*view.View[int]).Get }

func Unlinked(v *view.View[int]) { v.Tagged(); v.Twice() }
`

// checkedGenericConsumer indexes genericEngine, then the consumer type-checked
// against its view.
func checkedGenericConsumer(t *testing.T) []*ast.ParseResult {
	t.Helper()
	needGo(t)
	goSum := testutil.ServeGoModule(t, "example.org/engine", genericEngine)
	checkout := t.TempDir()
	writePeerTree(t, checkout, genericEngine)
	_, view := indexPeer(t, "engine", checkout)
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{"go.mod": usesGoMod, "go.sum": goSum, "use/use.go": genericConsumer})
	p := NewParser(crossAuth, "app", root)
	p.SetPeers(servedBy(view), rootModule(t, root))
	r, err := p.ParseFile(context.Background(), filepath.Join(root, "use/use.go"))
	if err != nil {
		t.Fatal(err)
	}
	app := []*ast.ParseResult{r}
	cfg := CheckConfig{Root: root, Admission: p.Admission(), Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}
	if f := Check(context.Background(), cfg, app); len(f) != 0 {
		t.Fatalf("type check failures: %v", f)
	}
	return app
}

// TestCheckedCallsLinkAnotherRepositorysGenericMethods: a checked call to a
// method of another repository's generic type links as a plain type's does,
// and a method value or expression is a use of it.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
func TestCheckedCallsLinkAnotherRepositorysGenericMethods(t *testing.T) {
	app := checkedGenericConsumer(t)
	const (
		prefix   = "acme.test.engine.golang.method."
		viewGet  = prefix + "view-view-go-View-Get"
		viewLen  = prefix + "view-view-go-View-Len"
		viewRun  = prefix + "view-more-go-View-Run"
		pairGet  = prefix + "view-view-go-Pair-Get"
		plainGet = prefix + "view-view-go-Plain-Get"
	)
	for _, tc := range []struct {
		fn          string
		call, value string
	}{
		{fn: "Control", call: plainGet},
		{fn: "Generic", call: viewGet},
		{fn: "ValueReceiver", call: viewLen},
		{fn: "OtherFile", call: viewRun},
		{fn: "TwoParams", call: pairGet},
		{fn: "Aliased", call: viewGet},
		{fn: "PromotedThere", call: viewGet},
		{fn: "PromotedHere", call: viewGet},
		{fn: "InGeneric", call: viewGet},
		{fn: "MethodValue", value: viewGet},
		{fn: "MethodExpr", value: viewGet},
		{fn: "Unlinked"},
	} {
		e := entityByID(app, peerFunction("app", tc.fn, "use/use.go"))
		if e.Provider != ast.ProviderChecked {
			t.Fatalf("%s provider = %q, want checked", tc.fn, e.Provider)
		}
		calls, uses := engineTargets(e)
		uses = slices.DeleteFunc(uses, func(id string) bool { return !strings.Contains(id, ".golang.method.") })
		var wantCalls, wantUses []string
		if tc.call != "" {
			wantCalls = []string{tc.call}
		}
		if tc.value != "" {
			wantUses = []string{tc.value}
		}
		if !slices.Equal(calls, wantCalls) || !slices.Equal(uses, wantUses) {
			t.Errorf("%s: calls %v, method uses %v, want calls %v uses %v", tc.fn, calls, uses, wantCalls, wantUses)
		}
	}
}

// TestHandCallsOnGenericTypesGetNoMethodEdge: without a type check, a call on
// a generic type links to no method, whether the type is another repository's
// or the caller's own. The plain type's call, beside them, links.
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestHandCallsOnGenericTypesGetNoMethodEdge(t *testing.T) {
	checkout := t.TempDir()
	writePeerTree(t, checkout, genericEngine)
	_, view := indexPeer(t, "engine", checkout)
	root := t.TempDir()
	writePeerTree(t, root, map[string]string{"go.mod": usesGoMod, "a.go": `package app

import "example.org/engine/view"

type Local[T any] struct{}

func (*Local[T]) Own() {}

func (l *Local[T]) viaReceiver() { l.Own() }

type Holder struct {
	*view.View[int]
	wrapped view.Wrapped
	alias   *view.IntView
}

func F(v *view.View[int], l *Local[int], h *Holder, p *view.Plain) {
	v.Get()
	l.Own()
	h.View.Get()
	h.wrapped.View.Get()
	h.alias.Get()
	p.Get()
}
`})
	methodEdges := func(id string) []string {
		return slices.DeleteFunc(peerCallsOf(t, "app", root, "a.go", id, servedBy(view)),
			func(c string) bool { return !strings.Contains(c, ".golang.method.") })
	}
	want := []string{"acme.test.engine.golang.method.view-view-go-Plain-Get"}
	if got := methodEdges(peerFunction("app", "F", "a.go")); !slices.Equal(got, want) {
		t.Errorf("F calls methods %v, want %v", got, want)
	}
	if got := methodEdges(peerMethod("app", "Local", "viaReceiver", "a.go")); len(got) != 0 {
		t.Errorf("viaReceiver calls methods %v, want none", got)
	}
}
