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
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// TestASTHandler_WatchEventTargetsOnlyWatchedPackages — a watched module
// seeded empty gains packages under node_modules and a hidden directory, which
// the watch skips, and an ordinary package; a caller then written at the root
// arrives through Handler.Watch naming the ordinary package's method and
// neither skipped one (review round 3, finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestASTHandler_WatchEventTargetsOnlyWatchedPackages(t *testing.T) {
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
	write("go.mod", "module example.com/w\n")

	auth := testAuthority("acme")
	h := asthandler.New(newTestLogger(), auth)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	events, err := h.Watch(ctx, &stubConfig{sourceType: "ast", path: root, language: "go", org: "acme", project: "w", watch: true})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}

	write("node_modules/dep/dep.go", "package dep\ntype T struct{}\nfunc (T) Skipped() {}\n")
	write(".cache/hp/hp.go", "package hp\ntype H struct{}\nfunc (H) Skipped() {}\n")
	write("lib/lib.go", "package lib\ntype L struct{}\nfunc (L) Run() {}\n")
	write("use.go", "package w\nimport (\n\t\"example.com/w/node_modules/dep\"\n\t\"example.com/w/.cache/hp\"\n\t\"example.com/w/lib\"\n)\n"+
		"func Use(a dep.T, b hp.H, c lib.L) { a.Skipped(); b.Skipped(); c.Run() }\n")

	want := semsourceast.NewScopedCodeEntity(auth, "golang", "w", semsourceast.TypeMethod, []string{"L"}, "Run", "lib/lib.go").ID
	for {
		var ev handler.ChangeEvent
		select {
		case ev = <-events:
		case <-ctx.Done():
			t.Fatal("no watch event carried the caller")
		}
		if filepath.Base(ev.Path) != "use.go" {
			continue
		}
		var calls []string
		for _, e := range ev.Entities {
			for _, edge := range e.Edges {
				if e.Instance == "Use" && edge.EdgeType == "calls" {
					calls = append(calls, edge.ToHint)
				}
			}
		}
		if !slices.Contains(calls, want) {
			continue // an event raced the write; a later one carries the file
		}
		for _, skipped := range []string{
			semsourceast.NewScopedCodeEntity(auth, "golang", "w", semsourceast.TypeMethod, []string{"T"}, "Skipped", "node_modules/dep/dep.go").ID,
			semsourceast.NewScopedCodeEntity(auth, "golang", "w", semsourceast.TypeMethod, []string{"H"}, "Skipped", ".cache/hp/hp.go").ID,
		} {
			if slices.Contains(calls, skipped) {
				t.Errorf("the watch event names %s, under a directory the watch skips", skipped)
			}
		}
		return
	}
}
