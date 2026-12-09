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

// TestASTHandler_OwnModuleUnderReplaceOrWorkspace is #641 review round 1: a
// parser no source gave a root claim (Handler.Ingest, Handler.Watch) still
// resolves a call into a package directly in the caller's own module under a
// root go.work or a covering replace, while the reported decoy and the
// canonical nested module stay external, on a full ingest and a watch event.
//
// spec: code-call-graph / Go in-repo cross-package calls resolve to the defining entity
func TestASTHandler_OwnModuleUnderReplaceOrWorkspace(t *testing.T) {
	const (
		runID  = "acme.test-platform.app.golang.function.api-api-go-Run"
		doID   = "acme.test-platform.app.golang.method.api-api-go-C-Do"
		marker = "external:example.org/one/api.Run"
	)
	api := "package api\n\ntype C struct{}\n\nfunc (C) Do() {}\n\nfunc Run() {}\n"
	use := "package one\n\nimport \"example.org/one/api\"\n\nfunc Use(c api.C) { api.Run(); c.Do() }\n"
	for name, tc := range map[string]struct {
		files       map[string]string
		want, avoid []string
	}{
		// Own-module package: the go command reads it from the main module.
		"plain": {files: map[string]string{"go.mod": "module example.org/one\n", "api/api.go": api},
			want: []string{runID, doID}},
		"workspace": {files: map[string]string{"go.mod": "module example.org/one\n", "go.work": "go 1.26\n\nuse .\n", "api/api.go": api},
			want: []string{runID, doID}},
		"replace_without_nested_module": {files: map[string]string{
			"go.mod": "module example.org/one\n\nreplace example.org/one/api => ./alt\n", "api/api.go": api},
			want: []string{runID, doID}},
		// #641's decoy and the canonical nested module stay withheld.
		"decoy": {files: map[string]string{
			"go.mod":       "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ./fork\n",
			"api/go.mod":   "module example.org/tools\n",
			"api/decoy.go": api,
			"fork/go.mod":  "module example.org/one/api\n", "fork/api.go": api},
			want:  []string{marker},
			avoid: []string{"acme.test-platform.app.golang.function.api-decoy-go-Run", "acme.test-platform.app.golang.method.api-decoy-go-C-Do"}},
		"canonical_nested_module": {files: map[string]string{
			"go.mod":     "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ./api\n",
			"api/go.mod": "module example.org/one/api\n", "api/api.go": api},
			want: []string{marker}, avoid: []string{runID, doID}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, src string) {
				t.Helper()
				abs := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for rel, src := range tc.files {
				write(rel, src)
			}
			write("use.go", use)
			check := func(how string, calls []string) {
				t.Helper()
				for _, id := range tc.want {
					if !slices.Contains(calls, id) {
						t.Errorf("%s: Use calls %v, want %s", how, calls, id)
					}
				}
				for _, id := range tc.avoid {
					if slices.Contains(calls, id) {
						t.Errorf("%s: Use calls %s", how, id)
					}
				}
			}

			h := asthandler.New(newTestLogger(), testAuthority("acme"))
			cfg := &stubConfig{sourceType: "ast", path: root, language: "go", org: "acme", project: "app", watch: true}
			ents, err := h.Ingest(context.Background(), cfg)
			if err != nil {
				t.Fatalf("Ingest: %v", err)
			}
			var full []string
			for _, e := range ents {
				for _, edge := range e.Edges {
					if e.Instance == "Use" && edge.EdgeType == "calls" {
						full = append(full, edge.ToHint)
					}
				}
			}
			check("full ingest", full)

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			events, err := h.Watch(ctx, cfg)
			if err != nil {
				t.Fatalf("Watch: %v", err)
			}
			edited := use + "\nfunc Edited() {}\n"
			write("use.go", edited)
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
				check("watch event", useCalls(ev))
				return
			}
		})
	}
}

// hasInstance reports whether a watch event carries an entity named name.
func hasInstance(ev handler.ChangeEvent, name string) bool {
	for _, e := range ev.Entities {
		if e.Instance == name {
			return true
		}
	}
	return false
}
