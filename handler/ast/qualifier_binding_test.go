package ast_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	asthandler "github.com/c360studio/semsource/handler/ast"
)

// TestASTHandler_FunctionQualifierBindsTheDeclaredName is #642 through a
// parser no source gave a peer snapshot (Handler.Ingest, Handler.Watch): the
// caller imports example.org/driver/v2, which declares package sdk, and its
// own example.org/app/sdk, whose decoy.go declares package localname, so
// sdk.Run() and sdk.New() take no ID or marker of app/sdk, with no replace,
// under a replace covering the driver and under a go.work, on a full ingest
// and a watch event. A call to a same-package helper proves the caller was
// parsed.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestASTHandler_FunctionQualifierBindsTheDeclaredName(t *testing.T) {
	const helperID = "acme.test-platform.app.golang.function.use-go-helper"
	avoid := []string{
		"acme.test-platform.app.golang.function.sdk-decoy-go-Run",
		"acme.test-platform.app.golang.function.sdk-decoy-go-New",
		"acme.test-platform.app.golang.method.sdk-decoy-go-C-Do",
		"external:example.org/app/sdk.Run",
		"external:example.org/app/sdk.New",
	}
	decoy := "package localname\n\ntype C struct{}\n\nfunc (c *C) Do() {}\n\nfunc New() *C { return nil }\n\nfunc Run() {}\n"
	use := "package app\n\nimport (\n\t\"example.org/app/sdk\"\n\t\"example.org/driver/v2\"\n)\n\nvar _ = localname.Run\n\n" +
		"func helper() {}\n\nfunc Use() { sdk.Run(); x := sdk.New(); x.Do(); helper() }\n"
	for name, gomod := range map[string]map[string]string{
		"no_replace": {"go.mod": "module example.org/app\n\nrequire example.org/driver/v2 v2.0.0\n"},
		"replace":    {"go.mod": "module example.org/app\n\nrequire example.org/driver/v2 v2.0.0\n\nreplace example.org/driver/v2 => ../driver\n"},
		"workspace":  {"go.mod": "module example.org/app\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t../driver\n)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"sdk/decoy.go": decoy, "use.go": use}
			for rel, src := range gomod {
				files[rel] = src
			}
			full, watch := ingestAndWatchUse(t, t.TempDir(), files)
			for how, calls := range map[string][]string{"full ingest": full, "watch event": watch} {
				if !slices.Contains(calls, helperID) {
					t.Errorf("%s: Use calls %v, want %s", how, calls, helperID)
				}
				for _, id := range avoid {
					if slices.Contains(calls, id) {
						t.Errorf("%s: Use calls %s", how, id)
					}
				}
			}
		})
	}
}

// TestASTHandler_NestedDecoyKeepsTheMarker is #642 review round 1 (record
// 7539210941, finding 2) through a parser with no peer snapshot: the caller
// imports example.org/app/sub, which a replace or go.work selects outside the
// tree as package sub, while a nested module at sub/ declares package decoy.
// The decoy's clause is not evidence, so the call keeps base's marker and
// takes no decoy ID, on a full ingest and a watch event.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestASTHandler_NestedDecoyKeepsTheMarker(t *testing.T) {
	const (
		marker  = "external:example.org/app/sub.F"
		decoyID = "acme.test-platform.app.golang.function.sub-decoy-go-F"
	)
	use := "package app\n\nimport \"example.org/app/sub\"\n\nfunc Use() { sub.F() }\n"
	for name, mod := range map[string]map[string]string{
		"replace":   {"go.mod": "module example.org/app\n\nrequire example.org/app/sub v0.0.0\n\nreplace example.org/app/sub => ../selected\n"},
		"workspace": {"go.mod": "module example.org/app\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t../selected\n)\n"},
	} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			writeTree(t, filepath.Join(parent, "selected"), map[string]string{
				"go.mod": "module example.org/app/sub\n", "s.go": "package sub\n\nfunc F() {}\n",
			})
			files := map[string]string{
				"sub/go.mod": "module example.org/decoy\n", "sub/decoy.go": "package decoy\n\nfunc F() {}\n", "use.go": use,
			}
			for rel, src := range mod {
				files[rel] = src
			}
			full, watch := ingestAndWatchUse(t, filepath.Join(parent, "app"), files)
			for how, calls := range map[string][]string{"full ingest": full, "watch event": watch} {
				if !slices.Contains(calls, marker) || slices.Contains(calls, decoyID) {
					t.Errorf("%s: Use calls %v, want %s and never %s", how, calls, marker, decoyID)
				}
			}
		})
	}
}

// writeTree writes files under root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// ingestAndWatchUse writes files under root, ingests it with a standalone
// handler, then edits use.go under a watch, and returns Use's calls from the
// full ingest and from the watch event that carries the edit.
func ingestAndWatchUse(t *testing.T, root string, files map[string]string) (full, watch []string) {
	t.Helper()
	writeTree(t, root, files)
	h := asthandler.New(newTestLogger(), testAuthority("acme"))
	cfg := &stubConfig{sourceType: "ast", path: root, language: "go", org: "acme", project: "app", watch: true}
	ents, err := h.Ingest(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	for _, e := range ents {
		for _, edge := range e.Edges {
			if e.Instance == "Use" && edge.EdgeType == "calls" {
				full = append(full, edge.ToHint)
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	events, err := h.Watch(ctx, cfg)
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	writeTree(t, root, map[string]string{"use.go": files["use.go"] + "\nfunc Edited() {}\n"})
	for {
		var ev handler.ChangeEvent
		select {
		case ev = <-events:
		case <-ctx.Done():
			t.Fatal("no watch event carried the edited caller")
		}
		if filepath.Base(ev.Path) != "use.go" || !hasInstance(ev, "Edited") {
			continue // an event raced the write; a later one carries the edit
		}
		return full, useCalls(ev)
	}
}

// TestASTHandler_SamePathExceptionNeedsTheBoundPackage is #642 review round 2
// (record 7539571911) through a parser with no peer snapshot: an alias binds
// q, and a later blank or dot import of the same decoded path names an
// unrelated directory in its literal (a nested module at q/ while
// example.org/app/q is required, or a directory literally named \x61 beside
// testdata/a/q). The decoy's F is never Use's target, on a full ingest and a
// watch event; the call keeps the spelled q.F.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestASTHandler_SamePathExceptionNeedsTheBoundPackage(t *testing.T) {
	layout := map[string]string{
		"go.mod":                    "module example.org/app\n\nrequire example.org/app/q v1.0.0\n",
		"q/go.mod":                  "module example.org/different\n",
		"q/decoy.go":                "package q\n\nfunc F() int { return 2 }\n",
		"testdata/a/q/selected.go":  "package q\n\nfunc F() int { return 1 }\n\nfunc Sel() {}\n",
		"testdata/\\x61/q/decoy.go": "package q\n\nfunc F() int { return 2 }\n",
	}
	decoys := []string{
		"acme.test-platform.app.golang.function.q-decoy-go-F",
		"acme.test-platform.app.golang.function.testdata--x61-q-decoy-go-8559f72f-F",
	}
	for name, tc := range map[string]struct{ imports, body string }{
		"nested_blank":  {"q \"example.org/app/q\"\n\t_ \"example.org/app/q\"", "q.F()"},
		"nested_dot":    {"q \"example.org/app/q\"\n\t. \"example.org/app/q\"", "q.F(); Sel()"},
		"escaped_blank": {"q \"example.org/app/testdata/a/q\"\n\t_ \"example.org/app/testdata/\\x61/q\"", "q.F()"},
		"escaped_dot":   {"q \"example.org/app/testdata/a/q\"\n\t. \"example.org/app/testdata/\\x61/q\"", "q.F(); Sel()"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"use.go": "package app\n\nimport (\n\t" + tc.imports + "\n)\n\nfunc Use() { " + tc.body + " }\n"}
			for rel, src := range layout {
				files[rel] = src
			}
			full, watch := ingestAndWatchUse(t, t.TempDir(), files)
			for how, calls := range map[string][]string{"full ingest": full, "watch event": watch} {
				for _, id := range decoys {
					if slices.Contains(calls, id) {
						t.Errorf("%s: Use calls the decoy %s", how, id)
					}
				}
			}
		})
	}
}
