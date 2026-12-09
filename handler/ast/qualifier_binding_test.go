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
			for rel, src := range gomod {
				write(rel, src)
			}
			write("sdk/decoy.go", decoy)
			write("use.go", use)
			check := func(how string, calls []string) {
				t.Helper()
				if !slices.Contains(calls, helperID) {
					t.Errorf("%s: Use calls %v, want %s", how, calls, helperID)
				}
				for _, id := range avoid {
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
			write("use.go", use+"\nfunc Edited() {}\n")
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
