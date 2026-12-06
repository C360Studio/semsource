package golang

import (
	"context"
	"fmt"
	goparser "go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// parseTreeInOrder writes files under a fresh root and parses the listed .go
// files in order with one Parser (so its caches carry between files), after
// setup configures it. It returns every entity by name.
func parseTreeInOrder(t *testing.T, files map[string]string, order []string, setup func(*Parser)) map[string]*ast.CodeEntity {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, files)
	p := NewParser(testAuthority("acme"), "proj", root)
	if setup != nil {
		setup(p)
	}
	byName := make(map[string]*ast.CodeEntity)
	for _, rel := range order {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, e := range res.Entities {
			byName[e.Name] = e
		}
	}
	return byName
}

// natsclientFiles is the #577 shape: a production constructor returning
// (*Client, error) and the method in a sibling file.
func natsclientFiles() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/app\n",
		"natsclient/client.go": "package natsclient\ntype Client struct{}\n" +
			"func NewClient(urls string) (*Client, error) { return &Client{}, nil }\n",
		"natsclient/sub.go": "package natsclient\nfunc (c *Client) SubscribeForRequests() {}\n",
	}
}

var subscribe = methodID("Client", "SubscribeForRequests", "natsclient/sub.go")

// TestGoParser_LocalFromSamePackageFunctionResult — rule (a): a short-declared
// local initialised by a package function's declared result types the method
// call, in an internal test (directly, in a t.Run closure, in a table entry),
// in production, and through an imported in-repo package (aliased and not).
// Oracle: the method definition's ID (methodID), and for production the
// caller's whole target list written out by hand.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
func TestGoParser_LocalFromSamePackageFunctionResult(t *testing.T) {
	t.Run("test", func(t *testing.T) {
		files := natsclientFiles()
		files["natsclient/x_test.go"] = "package natsclient\nimport \"testing\"\n" +
			"func TestSub(t *testing.T) {\n\tc, err := NewClient(\"u\")\n\t_ = err\n\tc.SubscribeForRequests()\n}\n" +
			"func TestSubClosure(t *testing.T) {\n\tc, _ := NewClient(\"u\")\n\tt.Run(\"x\", func(t *testing.T) { c.SubscribeForRequests() })\n}\n" +
			"func TestSubTable(t *testing.T) {\n\tc, _ := NewClient(\"u\")\n\tfor _, tc := range []struct{ f func() }{{func() { c.SubscribeForRequests() }}} {\n\t\ttc.f()\n\t}\n}\n"
		ents := parseAllGo(t, "proj", files)
		for _, caller := range []string{"TestSub", "TestSubClosure", "TestSubTable"} {
			if got := callsOf(t, ents, caller); !slices.Contains(got, subscribe) {
				t.Errorf("%s.Calls = %v, want to contain %s", caller, got, subscribe)
			}
		}
	})
	t.Run("production", func(t *testing.T) {
		files := natsclientFiles()
		files["natsclient/use.go"] = "package natsclient\nfunc helper() {}\n" +
			"func Use() {\n\tc, err := NewClient(\"u\")\n\t_ = err\n\tc.SubscribeForRequests()\n\thelper()\n}\n"
		ents := parseAllGo(t, "proj", files)
		want := []string{funcID("NewClient", "natsclient/client.go"), subscribe, funcID("helper", "natsclient/use.go")}
		if got := callsOf(t, ents, "Use"); !slices.Equal(got, want) {
			t.Errorf("Use.Calls = %v, want %v", got, want)
		}
	})
	t.Run("imported", func(t *testing.T) {
		files := natsclientFiles()
		files["svc/plain.go"] = "package svc\nimport \"example.com/app/natsclient\"\n" +
			"func Run() {\n\tc, _ := natsclient.NewClient(\"u\")\n\tc.SubscribeForRequests()\n}\n"
		files["svc/alias.go"] = "package svc\nimport nc \"example.com/app/natsclient\"\n" +
			"func RunAlias() {\n\tc, _ := nc.NewClient(\"u\")\n\tc.SubscribeForRequests()\n}\n"
		ents := parseAllGo(t, "proj", files)
		for _, caller := range []string{"Run", "RunAlias"} {
			if got := callsOf(t, ents, caller); !slices.Contains(got, subscribe) {
				t.Errorf("%s.Calls = %v, want to contain %s", caller, got, subscribe)
			}
		}
	})
}

// TestGoParser_ImportedInitializerNeedsOneBinding — an imported initializer
// gives no method edge unless exactly one import of the caller's file binds
// its qualifier to an admitted in-repo package of this module: duplicate
// aliases and an alias colliding with an unaliased package's declared name
// (each in both import orders), an external module, a blank or dot import, an
// excluded directory and a nested module all give none. `other` declares the
// same shape, so a wrong binding would show as its method. A plain import is
// the positive control in every parse.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
func TestGoParser_ImportedInitializerNeedsOneBinding(t *testing.T) {
	files := natsclientFiles()
	files["other/other.go"] = "package other\ntype Client struct{}\n" +
		"func NewClient(urls string) (*Client, error) { return &Client{}, nil }\n" +
		"func (c *Client) SubscribeForRequests() {}\n"
	files["nested/go.mod"] = "module example.com/app/nested\n"
	files["nested/n.go"] = "package nested\ntype Client struct{}\n" +
		"func NewClient(urls string) (*Client, error) { return &Client{}, nil }\n" +
		"func (c *Client) SubscribeForRequests() {}\n"
	body := "() {\n\tc, _ := %s.NewClient(\"u\")\n\tc.SubscribeForRequests()\n}\n"
	caller := func(file, imports, fn, qual string) {
		files["svc/"+file] = "package svc\nimport (\n" + imports + ")\n" + "func " + fn + fmt.Sprintf(body, qual)
	}
	caller("ok.go", "\t\"example.com/app/natsclient\"\n", "Control", "natsclient")
	caller("dup1.go", "\tnc \"example.com/app/natsclient\"\n\tnc \"example.com/app/other\"\n", "DupAB", "nc")
	caller("dup2.go", "\tnc \"example.com/app/other\"\n\tnc \"example.com/app/natsclient\"\n", "DupBA", "nc")
	caller("col1.go", "\tnatsclient \"example.com/app/other\"\n\t\"example.com/app/natsclient\"\n", "CollideAB", "natsclient")
	caller("col2.go", "\t\"example.com/app/natsclient\"\n\tnatsclient \"example.com/app/other\"\n", "CollideBA", "natsclient")
	caller("ext.go", "\t\"github.com/elsewhere/natsclient\"\n", "External", "natsclient")
	caller("blank.go", "\t_ \"example.com/app/natsclient\"\n", "Blank", "natsclient")
	caller("nest.go", "\t\"example.com/app/nested\"\n", "Nested", "nested")
	files["svc/dot.go"] = "package svc\nimport . \"example.com/app/natsclient\"\n" +
		"func Dot() {\n\tc, _ := NewClient(\"u\")\n\tc.SubscribeForRequests()\n}\n"
	order := []string{"svc/ok.go", "svc/dup1.go", "svc/dup2.go", "svc/col1.go", "svc/col2.go", "svc/ext.go",
		"svc/blank.go", "svc/nest.go", "svc/dot.go"}
	otherSub := methodID("Client", "SubscribeForRequests", "other/other.go")
	nestedSub := methodID("Client", "SubscribeForRequests", "nested/n.go")

	ents := parseTreeInOrder(t, files, order, nil)
	if got := callsOf(t, ents, "Control"); !slices.Contains(got, subscribe) {
		t.Fatalf("positive control: Control.Calls = %v, want %s", got, subscribe)
	}
	for _, fn := range []string{"DupAB", "DupBA", "CollideAB", "CollideBA", "External", "Blank", "Nested", "Dot"} {
		got := callsOf(t, ents, fn)
		for _, wrong := range []string{subscribe, otherSub, nestedSub} {
			if slices.Contains(got, wrong) {
				t.Errorf("%s.Calls = %v, want no method edge (got %s)", fn, got, wrong)
			}
		}
	}

	excluded := parseTreeInOrder(t, files, []string{"svc/ok.go"}, func(p *Parser) {
		p.SetDirAdmission(func(dir string) bool { return dir != "natsclient" })
	})
	if got := callsOf(t, excluded, "Control"); slices.Contains(got, subscribe) {
		t.Errorf("excluded package: Control.Calls = %v, want no method edge", got)
	}
}

// TestGoParser_TestDeclarationsTypeInternalTests — an internal test's local is
// typed by a helper declared in another internal test file (rule a) and by a
// field of a test struct reached through a typed parameter (rule b), the
// connectedRequestClient and tc.c shapes of #577. The receiver is not a
// parameter: a local read from its field stays untyped.
//
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestGoParser_TestDeclarationsTypeInternalTests(t *testing.T) {
	files := natsclientFiles()
	files["natsclient/helpers_test.go"] = "package natsclient\nimport \"testing\"\n" +
		"func connectedRequestClient(t *testing.T) *Client { c, _ := NewClient(\"u\"); return c }\n" +
		"type tableClient struct {\n\tc       *Client\n\trelease func()\n}\n" +
		"type suite struct{ c *Client }\n"
	files["natsclient/root_test.go"] = "package natsclient\nimport \"testing\"\n" +
		"func TestRoot(t *testing.T) {\n\tc := connectedRequestClient(t)\n\tc.SubscribeForRequests()\n}\n" +
		"func runTableOp(t *testing.T, tc *tableClient) {\n\tc := tc.c\n\tc.SubscribeForRequests()\n}\n" +
		"func (s *suite) viaReceiver() {\n\tc := s.c\n\tc.SubscribeForRequests()\n}\n"
	ents := parseAllGo(t, "proj", files)
	for _, caller := range []string{"TestRoot", "runTableOp"} {
		if got := callsOf(t, ents, caller); !slices.Contains(got, subscribe) {
			t.Errorf("%s.Calls = %v, want to contain %s", caller, got, subscribe)
		}
	}
	if got := callsOf(t, ents, "viaReceiver"); slices.Contains(got, subscribe) {
		t.Errorf("viaReceiver.Calls = %v, want no edge: rule (b) reads parameters, not the receiver", got)
	}
}

// TestGoParser_TestDeclarationsNeverReachProduction — test declarations never
// change a production caller's targets: with a competing NewStore in an
// internal test file (sorting before and after the production file) and a
// Linux-only test helper, parsed before and after the production caller, the
// production Use keeps exactly the hand-written targets it has with no test
// files; the internal test caller of the ambiguous NewStore gets no method
// edge; helper_linux_test.go is constrained; an external p_test caller cannot
// see internal test helpers.
//
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestGoParser_TestDeclarationsNeverReachProduction(t *testing.T) {
	get := methodID("Store", "Get", "store/store.go")
	wantUse := []string{funcID("NewStore", "store/new.go"), get}
	base := map[string]string{
		"go.mod": "module example.com/app\n",
		"store/store.go": "package store\ntype Store struct{}\nfunc (s *Store) Get() {}\n" +
			"type Other struct{}\nfunc (o *Other) Get() {}\n",
		"store/new.go": "package store\nfunc NewStore() (*Store, error) { return &Store{}, nil }\n",
		"store/use.go": "package store\nfunc Use() {\n\ts, _ := NewStore()\n\ts.Get()\n}\n",
	}
	plain := parseTreeInOrder(t, base, []string{"store/use.go"}, nil)
	if got := callsOf(t, plain, "Use"); !slices.Equal(got, wantUse) {
		t.Fatalf("without test files: Use.Calls = %v, want %v", got, wantUse)
	}
	for _, competitor := range []string{"store/a_test.go", "store/zz_test.go"} {
		files := map[string]string{}
		for k, v := range base {
			files[k] = v
		}
		files[competitor] = "package store\nfunc NewStore() (*Other, error) { return &Other{}, nil }\n"
		files["store/helper_linux_test.go"] = "package store\nfunc makeLinux() *Store { return &Store{} }\n"
		files["store/caller_test.go"] = "package store\nimport \"testing\"\n" +
			"func TestAmbiguous(t *testing.T) {\n\ts, _ := NewStore()\n\ts.Get()\n}\n" +
			"func TestLinuxOnly(t *testing.T) {\n\tm := makeLinux()\n\tm.Get()\n}\n"
		files["store/ext_test.go"] = "package store_test\nimport \"testing\"\n" +
			"func TestExternal(t *testing.T) {\n\tm := makeLinux()\n\tm.Get()\n}\n"
		tests := []string{"store/caller_test.go", "store/ext_test.go"}
		for _, order := range [][]string{
			append([]string{"store/use.go"}, tests...),
			append(slices.Clone(tests), "store/use.go"),
		} {
			ents := parseTreeInOrder(t, files, order, nil)
			if got := callsOf(t, ents, "Use"); !slices.Equal(got, wantUse) {
				t.Errorf("%s, order %v: Use.Calls = %v, want %v", competitor, order, got, wantUse)
			}
			otherGet := methodID("Other", "Get", "store/store.go")
			for _, fn := range []string{"TestAmbiguous", "TestLinuxOnly", "TestExternal"} {
				got := callsOf(t, ents, fn)
				if slices.Contains(got, get) || slices.Contains(got, otherGet) {
					t.Errorf("%s, order %v: %s.Calls = %v, want no method edge", competitor, order, fn, got)
				}
			}
		}
	}
}

// TestGoParser_UnsupportedLocalInitialisersInert — only rule (a) and (b)
// initialisers type a local. Each function below calls Get on a local the
// rules do not type, or whose initialiser is ambiguous, and must have no edge
// to K's Get; Typed is the positive control. FieldInProduction is rule (b)'s
// shape in a production file, where rule (b) never applies.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
func TestGoParser_UnsupportedLocalInitialisersInert(t *testing.T) {
	get := methodID("K", "Get", "u/k.go")
	files := map[string]string{
		"go.mod": "module example.com/app\n",
		"u/k.go": "package u\ntype K struct{}\nfunc (k *K) Get() {}\nfunc (k *K) Make() *K { return k }\n" +
			"type I interface{ Get() }\ntype Holder struct{ k *K }\n" +
			"func Mk() *K { return nil }\nfunc MkI() I { return nil }\nfunc MkS() []*K { return nil }\n" +
			"func Pair() (*K, error) { return nil, nil }\nfunc Gen[T any]() *K { return nil }\n",
		"u/dup_a.go":        "package u\nfunc Two() *K { return nil }\n",
		"u/dup_b.go":        "package u\nfunc Two() *K { return nil }\n",
		"u/con.go":          "package u\nfunc Con() *K { return nil }\n",
		"u/con_linux.go":    "package u\nfunc Con() *K { return nil }\n",
		"u/a_con2_linux.go": "package u\nfunc Con2() *K { return nil }\n",
		"u/con2.go":         "package u\nfunc Con2() *K { return nil }\n",
		"u/callers.go": "package u\n" +
			"func Typed() {\n\tx := Mk()\n\tx.Get()\n}\n" +
			"func TwoFiles() {\n\tx := Two()\n\tx.Get()\n}\n" +
			"func Constrained() {\n\tx := Con()\n\tx.Get()\n}\n" +
			"func ConstrainedFirst() {\n\tx := Con2()\n\tx.Get()\n}\n" +
			"func Generic() {\n\tx := Gen[int]()\n\tx.Get()\n\ty := Gen()\n\ty.Get()\n}\n" +
			"func Interface() {\n\tx := MkI()\n\tx.Get()\n}\n" +
			"func Slice() {\n\tx := MkS()\n\tx.Get()\n}\n" +
			"func Arity() {\n\tx := Pair()\n\tx.Get()\n\ta, b, c := Pair()\n\ta.Get()\n\t_, _ = b, c\n}\n" +
			"func MethodResult(k *K) {\n\tx := k.Make()\n\tx.Get()\n}\n" +
			"func Literal() {\n\tx := &K{}\n\tx.Get()\n\ty := new(K)\n\ty.Get()\n}\n" +
			"func Assert(v any) {\n\tx := v.(*K)\n\tx.Get()\n\tswitch ts := v.(type) {\n\tcase *K:\n\t\tts.Get()\n\t}\n}\n" +
			"func Range() {\n\tfor _, r := range []*K{{}} {\n\t\tr.Get()\n\t}\n}\n" +
			"func Receive(ch chan *K) {\n\tselect {\n\tcase sr := <-ch:\n\t\tsr.Get()\n\t}\n}\n" +
			"func Shadowed() {\n\tMk := func() *K { return nil }\n\tx := Mk()\n\tx.Get()\n}\n" +
			"func VarDecl() {\n\tvar x = Mk()\n\tx.Get()\n}\n" +
			"func IdentCopy(p *K) {\n\tx := p\n\tx.Get()\n}\n" +
			"func FieldInProduction(h *Holder) {\n\tx := h.k\n\tx.Get()\n}\n",
	}
	ents := parseAllGo(t, "proj", files)
	if got := callsOf(t, ents, "Typed"); !slices.Contains(got, get) {
		t.Fatalf("positive control: Typed.Calls = %v, want %s", got, get)
	}
	for _, fn := range []string{"TwoFiles", "Constrained", "ConstrainedFirst", "Generic", "Interface", "Slice",
		"Arity", "MethodResult", "Literal", "Assert", "Range", "Receive", "Shadowed", "VarDecl", "IdentCopy",
		"FieldInProduction"} {
		if got := callsOf(t, ents, fn); slices.Contains(got, get) {
			t.Errorf("%s.Calls = %v, want no edge to K.Get", fn, got)
		}
	}
}

// TestBuildConstrained_TestSuffix — go/build's goodOSArchFile drops a trailing
// `_test` before judging GOOS/GOARCH: helper_linux_test.go is Linux-only, while
// linux_test.go and x_test.go are not (the segment before the first `_` never
// counts).
//
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestBuildConstrained_TestSuffix(t *testing.T) {
	f, err := goparser.ParseFile(token.NewFileSet(), "p.go", "package p\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"helper_linux_test.go":       true,
		"helper_linux_amd64_test.go": true,
		"linux_test.go":              false,
		"x_test.go":                  false,
		"helper_test.go":             false,
	} {
		if got := buildConstrained(f, name); got != want {
			t.Errorf("buildConstrained(%s) = %v, want %v", name, got, want)
		}
	}
}

// TestGoParser_CgoRawImportConstrainsInitializers — review round 1, finding
// 1 (#563's classifier): a file importing C through a raw or escaped string
// literal is cgo-conditional, so its Make is not the unique constructor, for
// a production caller and for an internal test caller of a test-file helper.
// Oracle: with CGO_ENABLED=0 `go list` drops the cgo file and the !cgo file's
// `var Make` (a func value, never a declaration) is what x := Make() calls, so
// no Run of either type is confirmed. Plain is the positive control.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestGoParser_CgoRawImportConstrainsInitializers(t *testing.T) {
	clientRun := methodID("Client", "Run", "u/k.go")
	otherRun := methodID("Other", "Run", "u/k.go")
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod": "module example.com/app\n",
		"u/k.go": "package u\ntype Client struct{}\nfunc (Client) Run() {}\n" +
			"type Other struct{}\nfunc (Other) Run() {}\nfunc Plain() Client { return Client{} }\n",
		"u/lib_cgo.go":     "package u\nimport `C`\nfunc Make() Client { return Client{} }\n",
		"u/lib_nocgo.go":   "//go:build !cgo\n\npackage u\nvar Make = func() Other { return Other{} }\n",
		"u/esc_cgo.go":     "package u\nimport \"\\x43\"\nfunc MakeEsc() Client { return Client{} }\n",
		"u/use.go":         "package u\nfunc Use() {\n\tx := Make()\n\tx.Run()\n}\nfunc UseEsc() {\n\tx := MakeEsc()\n\tx.Run()\n}\nfunc UsePlain() {\n\tx := Plain()\n\tx.Run()\n}\n",
		"u/helper_test.go": "package u\nimport `C`\nfunc makeT() Client { return Client{} }\n",
		"u/caller_test.go": "package u\nimport \"testing\"\nfunc TestMake(t *testing.T) {\n\tx := makeT()\n\tx.Run()\n}\n",
	})
	if got := callsOf(t, ents, "UsePlain"); !slices.Contains(got, clientRun) {
		t.Fatalf("positive control: UsePlain.Calls = %v, want %s", got, clientRun)
	}
	for _, fn := range []string{"Use", "UseEsc", "TestMake"} {
		got := callsOf(t, ents, fn)
		if slices.Contains(got, clientRun) || slices.Contains(got, otherRun) {
			t.Errorf("%s.Calls = %v, want no Run edge: the constructor's file is cgo-conditional", fn, got)
		}
	}
}

// TestGoParser_LocalPathBindsQualifiersUniquely — review round 1, finding 2:
// on a typed local's path every qualifier binds through exactly one import of
// the file that wrote the type: the constructor's result, a field hop's field
// and a rule (b) parameter. qa and qb both declare `package q` with the same
// shape, so a first-match binding would show as one of their Run methods. Each
// case runs for duplicate aliases in both orders and an alias colliding with an
// unaliased package's declared name in both orders; the single-import variants
// are the positive controls and must reach qa's Run.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestGoParser_LocalPathBindsQualifiersUniquely(t *testing.T) {
	q := "package q\ntype Client struct{}\nfunc (Client) Run() {}\ntype Holder struct{ C Client }\n"
	files := map[string]string{
		"go.mod":     "module example.com/app\n",
		"qa/q.go":    q,
		"qb/q.go":    q,
		"use/use.go": "package use\n",
	}
	variants := map[string]string{
		"OK":         "\t\"example.com/app/qa\"\n",
		"DupAB":      "\tq \"example.com/app/qa\"\n\tq \"example.com/app/qb\"\n",
		"DupBA":      "\tq \"example.com/app/qb\"\n\tq \"example.com/app/qa\"\n",
		"AliasFirst": "\tq \"example.com/app/qb\"\n\t\"example.com/app/qa\"\n",
		"AliasLast":  "\t\"example.com/app/qa\"\n\tq \"example.com/app/qb\"\n",
	}
	var callers []string
	for v, imports := range variants {
		// The constructor's result and a field's type are written in mk/<v>.go.
		files["mk/"+v+".go"] = "package mk\nimport (\n" + imports + ")\n" +
			"func New" + v + "() q.Client { return q.Client{} }\n" +
			"type Holder" + v + " struct{ C q.Client }\n" +
			"func MakeHolder" + v + "() Holder" + v + " { return Holder" + v + "{} }\n"
		files["use/"+v+".go"] = "package use\nimport \"example.com/app/mk\"\n" +
			"func Result" + v + "() {\n\tx := mk.New" + v + "()\n\tx.Run()\n}\n" +
			"func Hop" + v + "() {\n\th := mk.MakeHolder" + v + "()\n\th.C.Run()\n}\n"
		// A rule (b) parameter typed q.Holder in the caller's file, and a field
		// of a test struct whose declaring test file has the same imports.
		files["use/"+v+"_test.go"] = "package use\nimport (\n" + imports + ")\n" +
			"type tHolder" + v + " struct{ C q.Client }\n" +
			"func Param" + v + "(o *q.Holder) {\n\tc := o.C\n\tc.Run()\n}\n" +
			"func Field" + v + "(p *tHolder" + v + ") {\n\tx := p.C\n\tx.Run()\n}\n"
		callers = append(callers, "Result"+v, "Hop"+v, "Param"+v, "Field"+v)
	}
	ents := parseAllGo(t, "proj", files)
	qaRun, qbRun := methodID("Client", "Run", "qa/q.go"), methodID("Client", "Run", "qb/q.go")
	for _, fn := range callers {
		got := callsOf(t, ents, fn)
		ok := strings.HasSuffix(fn, "OK")
		if ok && !slices.Contains(got, qaRun) {
			t.Errorf("positive control %s.Calls = %v, want %s", fn, got, qaRun)
		}
		if !ok && (slices.Contains(got, qaRun) || slices.Contains(got, qbRun)) {
			t.Errorf("%s.Calls = %v, want no Run edge: its qualifier binds two packages", fn, got)
		}
	}
}

// TestGoParser_ExternalTestPackageTypesNoLocal — review round 1, finding 3:
// an external test package (package svc_test) types no local, so its imported
// constructor call gives no method edge, while the same call in production
// and in an internal test does.
//
// spec: code-call-graph / Go locals are typed by a unique package function result
func TestGoParser_ExternalTestPackageTypesNoLocal(t *testing.T) {
	run := methodID("Client", "Run", "dep/dep.go")
	call := "{\n\tx := dep.New()\n\tx.Run()\n}\n"
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":         "module example.com/app\n",
		"dep/dep.go":     "package dep\ntype Client struct{}\nfunc (Client) Run() {}\nfunc New() Client { return Client{} }\n",
		"svc/svc.go":     "package svc\nimport \"example.com/app/dep\"\nfunc Prod() " + call,
		"svc/in_test.go": "package svc\nimport \"example.com/app/dep\"\nfunc Internal() " + call,
		"svc/ex_test.go": "package svc_test\nimport \"example.com/app/dep\"\nfunc External() " + call,
	})
	for _, fn := range []string{"Prod", "Internal"} {
		if got := callsOf(t, ents, fn); !slices.Contains(got, run) {
			t.Errorf("%s.Calls = %v, want %s", fn, got, run)
		}
	}
	if got := callsOf(t, ents, "External"); slices.Contains(got, run) {
		t.Errorf("External.Calls = %v, want no edge from an external test package", got)
	}
}

// TestGoParser_InternalTestFieldHopsSeeTestFields — review round 1, finding 4:
// a field chain from either local form in an internal test reads the package's
// combined field declarations at each hop: h := MakeHolder(); h.C.Run() and
// h := o.H; h.C.Run(), with Holder and Outer declared in a test file, reach
// the production Client.Run.
//
// spec: code-call-graph / Test declarations type only same-package internal test callers
func TestGoParser_InternalTestFieldHopsSeeTestFields(t *testing.T) {
	run := methodID("Client", "Run", "u/k.go")
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod": "module example.com/app\n",
		"u/k.go": "package u\ntype Client struct{}\nfunc (Client) Run() {}\n",
		"u/h_test.go": "package u\ntype Holder struct{ C Client }\nfunc MakeHolder() Holder { return Holder{} }\n" +
			"type Outer struct{ H Holder }\n",
		"u/c_test.go": "package u\nimport \"testing\"\n" +
			"func TestHop(t *testing.T) {\n\th := MakeHolder()\n\th.C.Run()\n}\n" +
			"func viaParam(o *Outer) {\n\th := o.H\n\th.C.Run()\n}\n",
	})
	for _, fn := range []string{"TestHop", "viaParam"} {
		if got := callsOf(t, ents, fn); !slices.Contains(got, run) {
			t.Errorf("%s.Calls = %v, want %s", fn, got, run)
		}
	}
}
