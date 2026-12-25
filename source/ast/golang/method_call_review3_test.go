package golang

import (
	"slices"
	"testing"
)

// TestGoParser_FirstDotAndCgoOverridesAreConditional — two overrides of a
// promoted method that only some builds compile, so a common caller gives no
// edge; an unconditional direct method still resolves. Oracle, `go list -f
// '{{.GoFiles}} {{.CgoFiles}}' ./p` on this fixture (Go 1.26, 2026-12-03):
//
//	GOOS=linux  CGO_ENABLED=0: GoFiles=[common.go impl_linux.gen.go] CgoFiles=[]
//	GOOS=darwin CGO_ENABLED=0: GoFiles=[common.go]                   CgoFiles=[]
//	GOOS=darwin CGO_ENABLED=1: GoFiles=[common.go]                   CgoFiles=[cgo.go]
//
// impl_linux.gen.go is Linux-only by the name before its first dot; cgo.go
// imports "C" (review round 3, finding 1).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FirstDotAndCgoOverridesAreConditional(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/common.go": "package p\ntype Base struct{}\nfunc (Base) Run() {}\ntype S struct{ Base }\ntype T struct{ Base }\n" +
			"type V struct{}\nfunc (V) Run() {}\n" +
			"func UseS(s S) { s.Run() }\nfunc UseT(t T) { t.Run() }\nfunc Control(v V) { v.Run() }\n",
		"p/impl_linux.gen.go": "package p\nfunc (S) Run() {}\n",
		"p/cgo.go":            "package p\n\nimport \"C\"\n\nfunc (T) Run() {}\n",
	})
	for caller, forbidden := range map[string][]string{
		"UseS": {methodID("S", "Run", "p/impl_linux.gen.go"), methodID("Base", "Run", "p/common.go")},
		"UseT": {methodID("T", "Run", "p/cgo.go"), methodID("Base", "Run", "p/common.go")},
	} {
		calls := callsOf(t, ents, caller)
		for _, id := range forbidden {
			if slices.Contains(calls, id) {
				t.Errorf("%s names %s, which some builds do not compile: %v", caller, id, calls)
			}
		}
	}
	if want := methodID("V", "Run", "p/common.go"); !slices.Contains(callsOf(t, ents, "Control"), want) {
		t.Errorf("unconditional method lost its edge: want %s", want)
	}
}

// TestGoParser_RawStringCgoOverrideIsConditional — #563: an override in a
// file importing C through a raw string literal is cgo-conditional, like the
// quoted spelling above. Oracle, `go list -f '{{.GoFiles}} {{.CgoFiles}}
// {{.IgnoredGoFiles}}' ./p` on this fixture (Go 1.26.1, 2026-12-25):
//
//	CGO_ENABLED=0: GoFiles=[common.go] CgoFiles=[]          Ignored=[cgo_raw.go]
//	CGO_ENABLED=1: GoFiles=[common.go] CgoFiles=[cgo_raw.go] (cgo then fails:
//	               cannot find import "C")
//
// so the only build that compiles calls the promoted Base.Run, and a common
// caller must not name the override. V is the unconditional control.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_RawStringCgoOverrideIsConditional(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/common.go": "package p\ntype Base struct{}\nfunc (Base) Run() {}\ntype T struct{ Base }\n" +
			"type V struct{}\nfunc (V) Run() {}\nfunc UseT(t T) { t.Run() }\nfunc Control(v V) { v.Run() }\n",
		"p/cgo_raw.go": "package p\n\nimport `C`\n\nfunc (T) Run() {}\n",
	})
	if id := methodID("T", "Run", "p/cgo_raw.go"); slices.Contains(callsOf(t, ents, "UseT"), id) {
		t.Errorf("UseT names %s, which the cgo-disabled build ignores", id)
	}
	if want := methodID("V", "Run", "p/common.go"); !slices.Contains(callsOf(t, ents, "Control"), want) {
		t.Errorf("unconditional method lost its edge: want %s", want)
	}
}
