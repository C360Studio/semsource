package golang

import (
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// methodID is the oracle for a method definition's entity ID: receiver type
// name as scope, built against the file declaring the method.
func methodID(recv, name, file string) string {
	return ast.NewScopedCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeMethod, []string{recv}, name, file).ID
}

// TestGoParser_MethodCallOnReceiverAndParam — calls on the enclosing receiver
// and on pointer and value parameters resolve to the method declared in a
// sibling file, byte-matching the definition.
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_MethodCallOnReceiverAndParam(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":       "module example.com/app\n",
		"kv/store.go":  "package kv\ntype KVStore struct{}\n",
		"kv/update.go": "package kv\nfunc (kv *KVStore) UpdateWithRetryRead() {}\n",
		"kv/caller.go": "package kv\n" +
			"func (kv *KVStore) Update() { kv.UpdateWithRetryRead() }\n" +
			"func UsePtr(s *KVStore) { s.UpdateWithRetryRead() }\n" +
			"func UseVal(s KVStore) { s.UpdateWithRetryRead() }\n",
	})
	want := methodID("KVStore", "UpdateWithRetryRead", "kv/update.go")
	if def := ents["UpdateWithRetryRead"]; def == nil || def.ID != want {
		t.Fatalf("definition ID = %v, oracle %s", def, want)
	}
	for _, caller := range []string{"Update", "UsePtr", "UseVal"} {
		e := ents[caller]
		if e == nil {
			t.Fatalf("missing %s", caller)
		}
		if !slices.Contains(e.Calls, want) {
			t.Errorf("%s.Calls = %v, want to contain %s", caller, e.Calls, want)
		}
	}
}

// TestGoParser_MethodCallThroughField — declared fields, one and two hops,
// same package and in-repo import, typed through the declaring file's own
// import alias; an embedded field named explicitly is a declared field.
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_MethodCallThroughField(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod": "module example.com/app\n",
		"natsclient/client.go": "package natsclient\ntype Client struct{}\n" +
			"func (c *Client) RequestClassified() {}\n",
		"svc/deps.go": "package svc\nimport nc \"example.com/app/natsclient\"\n" +
			"type Dependencies struct { Manager *nc.Client }\n",
		"svc/svc.go": "package svc\nimport \"example.com/app/natsclient\"\n" +
			"type Component struct { natsClient *natsclient.Client; deps Dependencies }\n" +
			"type Wrap struct{ *natsclient.Client }\n" +
			"func (c *Component) Run() { c.natsClient.RequestClassified() }\n" +
			"func (c *Component) Deep() { c.deps.Manager.RequestClassified() }\n" +
			"func NewComponentManager(deps *Dependencies) { deps.Manager.RequestClassified() }\n" +
			"func (w Wrap) Named() { w.Client.RequestClassified() }\n",
	})
	want := methodID("Client", "RequestClassified", "natsclient/client.go")
	for _, caller := range []string{"Run", "Deep", "NewComponentManager", "Named"} {
		e := ents[caller]
		if e == nil {
			t.Fatalf("missing %s", caller)
		}
		if !slices.Contains(e.Calls, want) {
			t.Errorf("%s.Calls = %v, want to contain %s", caller, e.Calls, want)
		}
	}
}

// TestGoParser_SelectorCallNoBareNameFallback — a method selector whose
// receiver type is not confirmed never targets the caller package's function
// of the same name; a package-qualified call still resolves.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_SelectorCallNoBareNameFallback(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":       "module example.com/app\n",
		"util/util.go": "package util\nfunc Sanitize() {}\n",
		"svc/svc.go": "package svc\nimport (\n\t\"net\"\n\t\"example.com/app/util\"\n)\n" +
			"func Close() {}\n" +
			"type T struct{ conn net.Conn }\n" +
			"func mk() *T { return nil }\n" +
			"func (a *T) Run() { a.conn.Close(); mk().Close(); util.Sanitize() }\n",
	})
	run := ents["Run"]
	if run == nil {
		t.Fatalf("missing Run: %v", ents)
	}
	wrong := ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeFunction, "Close", "svc/svc.go").ID
	if slices.Contains(run.Calls, wrong) {
		t.Errorf("selector call fell back to package func Close: %v", run.Calls)
	}
	qualified := ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeFunction, "Sanitize", "util/util.go").ID
	if !slices.Contains(run.Calls, qualified) {
		t.Errorf("package-qualified call lost: Calls = %v, want %s", run.Calls, qualified)
	}
}

// TestGoParser_UnsupportedReceiversInert — interface fields, promoted methods,
// local variables, generic functions and types, and external types give no
// method edge, even when a same-package type declares the method.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_UnsupportedReceiversInert(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod": "module example.com/app\n",
		"p/p.go": "package p\nimport \"strings\"\n" +
			"type requester interface{ RequestClassified() }\n" +
			"type impl struct{}\nfunc (impl) RequestClassified() {}\n" +
			"type Base struct{}\nfunc (*Base) Close() {}\n" +
			"type Store struct{ *Base }\n" +
			"type R struct{ requester requester }\n" +
			"type Box[T any] struct{ v *Base }\n" +
			"func (r *R) ViaInterface() { r.requester.RequestClassified() }\n" +
			"func (s *Store) Promoted() { s.Close() }\n" +
			"func Local() { kv := &Base{}; kv.Close() }\n" +
			"func Generic[T any](b *Base) { b.Close() }\n" +
			"func (x *Box[T]) OnGeneric() { x.v.Close() }\n" +
			"func External(b *strings.Builder) { b.Reset() }\n",
	})
	implID := methodID("impl", "RequestClassified", "p/p.go")
	closeID := methodID("Base", "Close", "p/p.go")
	for caller, forbidden := range map[string]string{
		"ViaInterface": implID,
		"Promoted":     closeID,
		"Local":        closeID,
		"Generic":      closeID,
		"OnGeneric":    closeID,
	} {
		e := ents[caller]
		if e == nil {
			t.Fatalf("missing %s", caller)
		}
		if slices.Contains(e.Calls, forbidden) {
			t.Errorf("%s.Calls = %v, want no edge to %s", caller, e.Calls, forbidden)
		}
	}
	ext := ents["External"]
	if ext == nil {
		t.Fatal("missing External")
	}
	// The raw "b.Reset" names no entity, so it is inert; any entity ID is an edge.
	for _, c := range ext.Calls {
		if strings.HasPrefix(c, "acme.") {
			t.Errorf("external receiver produced an edge: %v", ext.Calls)
		}
	}
}

// TestGoParser_MethodCallDedupByTarget — two receivers spelled `c`, one
// shadowing the other in a function literal, reach two distinct methods.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_MethodCallDedupByTarget(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/p.go": "package p\n" +
			"type A struct{}\nfunc (*A) Run() {}\n" +
			"type B struct{}\nfunc (*B) Run() {}\n" +
			"func (c *A) Go() { c.Run(); f := func(c *B) { c.Run() }; _ = f }\n",
	})
	g := ents["Go"]
	if g == nil {
		t.Fatalf("missing Go: %v", ents)
	}
	for _, want := range []string{methodID("A", "Run", "p/p.go"), methodID("B", "Run", "p/p.go")} {
		if !slices.Contains(g.Calls, want) {
			t.Errorf("Go.Calls = %v, want to contain %s", g.Calls, want)
		}
	}
}
