package golang

import (
	"slices"
	"testing"
)

// TestGoParser_ImportLiteralIsDecodedForMethods — the method import table
// decodes the path literal as the compiler does, so an escaped ("…/\x71") or
// backquoted import of q still binds, with and without an alias, through a
// parameter and through a declared field (review round 10,
// https://github.com/C360Studio/semsource/pull/546#issuecomment-7414293356).
// Oracle: `go list -f '{{.Imports}}'` reports [example.org/probe/q] for all
// four callers and `go build ./...` passes (Go 1.26, 2026-12-04).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_ImportLiteralIsDecodedForMethods(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"escalias/c.go": "package escalias\n\nimport chosen \"example.org/probe/\\x71\"\n\nfunc Callescalias(x chosen.T) { x.Run() }\n\ntype Hescalias struct{ F chosen.T }\n\nfunc Throughescalias(h Hescalias) { h.F.Run() }\n",
		"escplain/c.go": "package escplain\n\nimport \"example.org/probe/\\x71\"\n\nfunc Callescplain(x actual.T) { x.Run() }\n\ntype Hescplain struct{ F actual.T }\n\nfunc Throughescplain(h Hescplain) { h.F.Run() }\n",
		"go.mod":        "module example.org/probe\n",
		"q/q.go":        "package actual\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"rawalias/c.go": "package rawalias\n\nimport chosen `example.org/probe/q`\n\nfunc Callrawalias(x chosen.T) { x.Run() }\n\ntype Hrawalias struct{ F chosen.T }\n\nfunc Throughrawalias(h Hrawalias) { h.F.Run() }\n",
		"rawplain/c.go": "package rawplain\n\nimport `example.org/probe/q`\n\nfunc Callrawplain(x actual.T) { x.Run() }\n\ntype Hrawplain struct{ F actual.T }\n\nfunc Throughrawplain(h Hrawplain) { h.F.Run() }\n",
	})
	want := methodID("T", "Run", "q/q.go")
	for _, form := range []string{"escalias", "escplain", "rawalias", "rawplain"} {
		for _, caller := range []string{"Call" + form, "Through" + form} {
			if calls := callsOf(t, ents, caller); !slices.Contains(calls, want) {
				t.Errorf("%s.Calls = %v, want %s", caller, calls, want)
			}
		}
	}
}
