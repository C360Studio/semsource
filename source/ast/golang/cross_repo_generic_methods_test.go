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

// skewedEngine is the checkout that is indexed: View and Plain are generic.
var skewedEngine = map[string]string{
	"go.mod": "module example.org/engine\n\ngo 1.22\n",
	"view/view.go": `package view

type View[T any] struct{}

func (View[T]) Run() {}

type Holder struct{ V View[int] }

func New() View[int] { return View[int]{} }
`,
}

// plainEngine is the checkout that is indexed: View is a plain concrete type.
var plainEngine = map[string]string{
	"go.mod": "module example.org/engine\n\ngo 1.22\n",
	"view/view.go": `package view

type View struct{}

func (View) Run() {}

type Holder struct{ V View }

func New() View { return View{} }
`,
}

// TestPinnedReceiverDecidesTheMethodLink: the consumer compiles against an
// older version that declares View otherwise than the indexed checkout. A
// checked call or value on an interface there selected no implementation, so
// it links to no method, on the check and when it is applied again (#765); one
// on a plain type links to no method of a generic type (#755). A concrete
// type's links. By hand only the indexed declarations are read, so a call they
// type as the plain View keeps its link even when the pin has an interface
// (#767).
// spec: code-call-graph / Checked Go uses of another indexed repository's declarations link to its admitted entity
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestPinnedReceiverDecidesTheMethodLink(t *testing.T) {
	needGo(t)
	const runID = "acme.test.engine.golang.method.view-view-go-View-Run"
	const rest = "\n\ntype Holder struct{ V View%s }\n\nfunc New() View%s { return Make() }\n"
	allCalls := []string{"Param", "Field", "PeerField", "Constructed"}
	for _, tc := range []struct {
		name, decl, arg string
		links           bool // in checked code: every call, and the value
		indexed         map[string]string
		hand            []string // the functions whose call links by hand
	}{
		{"interface", "type View interface{ Run() }\n\ntype impl struct{}\n\nfunc (impl) Run() {}\n\nfunc Make() View { return impl{} }", "", false, skewedEngine, nil},
		{"generic interface", "type View[T any] interface{ Run() }\n\ntype impl struct{}\n\nfunc (impl) Run() {}\n\nfunc Make() View[int] { return impl{} }", "[int]", false, skewedEngine, nil},
		{"plain type", "type View struct{}\n\nfunc (View) Run() {}\n\nfunc Make() View { return View{} }", "", false, skewedEngine, nil},
		{"generic type", "type View[T any] struct{}\n\nfunc (View[T]) Run() {}\n\nfunc Make() View[int] { return View[int]{} }", "[int]", true, skewedEngine, nil},
		{"interface against plain", "type View interface{ Run() }\n\ntype impl struct{}\n\nfunc (impl) Run() {}\n\nfunc Make() View { return impl{} }", "", false, plainEngine, allCalls},
		// Written view.View[int], the type is not followed by hand; the
		// library's own field and constructor are read from the indexed checkout.
		{"generic interface against plain", "type View[T any] interface{ Run() }\n\ntype impl struct{}\n\nfunc (impl) Run() {}\n\nfunc Make() View[int] { return impl{} }", "[int]", false, plainEngine, []string{"PeerField", "Constructed"}},
		{"plain type against plain", "type View struct{}\n\nfunc (View) Run() {}\n\nfunc Make() View { return View{} }", "", true, plainEngine, allCalls},
	} {
		pinned := map[string]string{
			"go.mod":       "module example.org/engine\n\ngo 1.22\n",
			"view/view.go": "package view\n\n" + tc.decl + strings.ReplaceAll(rest, "%s", tc.arg),
		}
		src := strings.ReplaceAll(`package use

import "example.org/engine/view"

type S struct{ v view.View%s }

func Param(v view.View%s) { v.Run() }

func Value(v view.View%s) func() { return v.Run }

func (s *S) Field() { s.v.Run() }

func PeerField(h view.Holder) { h.V.Run() }

func Constructed() {
	v := view.New()
	v.Run()
}
`, "%s", tc.arg)
		ids := map[string]string{
			"Param":       peerFunction("app", "Param", "use/use.go"),
			"Value":       peerFunction("app", "Value", "use/use.go"),
			"Field":       peerMethod("app", "S", "Field", "use/use.go"),
			"PeerField":   peerFunction("app", "PeerField", "use/use.go"),
			"Constructed": peerFunction("app", "Constructed", "use/use.go"),
		}
		for _, vendored := range []bool{false, true} {
			name := tc.name
			files := map[string]string{"go.mod": usesGoMod, "use/use.go": src}
			if vendored {
				name += ", vendored"
				files["vendor/modules.txt"] = "# example.org/engine v1.0.0\n## explicit; go 1.22\nexample.org/engine/view\n"
				files["vendor/example.org/engine/view/view.go"] = pinned["view/view.go"]
			}
			t.Run(name, func(t *testing.T) {
				if vendored {
					t.Setenv("GOPROXY", "off")
					t.Setenv("GOFLAGS", "")
				} else {
					files["go.sum"] = testutil.ServeGoModule(t, "example.org/engine", pinned)
				}
				checkout, root := t.TempDir(), t.TempDir()
				writePeerTree(t, checkout, tc.indexed)
				_, view := indexPeer(t, "engine", checkout)
				writePeerTree(t, root, files)
				p := NewParser(crossAuth, "app", root)
				parse := func(peers PeerLookup) []*ast.ParseResult {
					p.SetPeers(peers, rootModule(t, root))
					r, err := p.ParseFile(context.Background(), filepath.Join(root, "use/use.go"))
					if err != nil {
						t.Fatal(err)
					}
					return []*ast.ParseResult{r}
				}
				verify := func(step, provider string, results []*ast.ParseResult, linked []string) {
					t.Helper()
					for fn, id := range ids {
						e := entityByID(results, id)
						if (e.Provider == ast.ProviderChecked) != (provider == ast.ProviderChecked) {
							t.Fatalf("%s: %s provider = %q, want %q", step, fn, e.Provider, provider)
						}
						calls, uses := engineTargets(e)
						notMethod := func(id string) bool { return !strings.Contains(id, ".golang.method.") }
						calls, uses = slices.DeleteFunc(calls, notMethod), slices.DeleteFunc(uses, notMethod)
						var wantCalls, wantUses []string
						switch {
						case !slices.Contains(linked, fn):
						case fn == "Value":
							wantUses = []string{runID}
						default:
							wantCalls = []string{runID}
						}
						if !slices.Equal(calls, wantCalls) || !slices.Equal(uses, wantUses) {
							t.Errorf("%s: %s calls %v, uses %v, want calls %v, uses %v", step, fn, calls, uses, wantCalls, wantUses)
						}
					}
				}
				verify("by hand", "", parse(servedBy(view)), tc.hand)
				var checked []string
				if tc.links {
					checked = append([]string{"Value"}, allCalls...)
				}

				// Checked before the engine was indexed, then applied again
				// with it, as a source indexed once is re-linked.
				first := parse(nil)
				res, failures := Resolve(context.Background(), CheckConfig{Root: root, Admission: p.Admission(),
					Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}, first)
				if len(failures) != 0 {
					t.Fatalf("type check failures: %v", failures)
				}
				again := parse(servedBy(view))
				res.Apply(again, p.Admission())
				verify("applied again", ast.ProviderChecked, again, checked)

				fresh := parse(servedBy(view))
				if f := Check(context.Background(), CheckConfig{Root: root, Admission: p.Admission(),
					Loads: []CheckLoad{{Dir: root, Pattern: "./..."}}}, fresh); len(f) != 0 {
					t.Fatalf("type check failures: %v", f)
				}
				verify("checked", ast.ProviderChecked, fresh, checked)
			})
		}
	}
}
