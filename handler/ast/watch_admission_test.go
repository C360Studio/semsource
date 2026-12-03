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

// TestASTHandler_WatchCallerAndDefinitionAgree — for vendor (never watched),
// myvendor (watched, but its file events are dropped by the "vendor/" event
// filter) and an ordinary package, a caller arriving through Handler.Watch
// names the package's method exactly when the watch delivers the file that
// defines it (final review round, finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestASTHandler_WatchCallerAndDefinitionAgree(t *testing.T) {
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
	pkgs := map[string]string{"vendor/vd": "VD", "myvendor": "MV", "lib": "L"}
	for dir := range pkgs {
		// Directories exist before the watch starts, so no event races a
		// new-directory watch.
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	auth := testAuthority("acme")
	h := asthandler.New(newTestLogger(), auth)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	events, err := h.Watch(ctx, &stubConfig{sourceType: "ast", path: root, language: "go", org: "acme", project: "w", watch: true})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}

	defFile := map[string]string{}
	for dir, typ := range pkgs {
		defFile[dir] = dir + "/def.go"
		write(defFile[dir], "package "+filepath.Base(dir)+"\ntype "+typ+" struct{}\nfunc ("+typ+") Run() {}\n")
	}
	write("use.go", "package w\nimport (\n\t\"example.com/w/vendor/vd\"\n\t\"example.com/w/myvendor\"\n\t\"example.com/w/lib\"\n)\n"+
		"func Use(a vd.VD, b myvendor.MV, c lib.L) { a.Run(); b.Run(); c.Run() }\n")

	delivered := map[string]bool{}
	var calls []string
	next := func() handler.ChangeEvent {
		t.Helper()
		select {
		case ev := <-events:
			rel := ev.Path // repo-relative, as the watcher reports it
			if filepath.IsAbs(rel) {
				rel, _ = filepath.Rel(root, rel)
			}
			if len(ev.Entities) > 0 {
				delivered[filepath.ToSlash(rel)] = true
			}
			return ev
		case <-ctx.Done():
			t.Fatalf("watch events stopped; delivered %v", delivered)
			return handler.ChangeEvent{}
		}
	}
	libID := semsourceast.NewScopedCodeEntity(auth, "golang", "w", semsourceast.TypeMethod, []string{"L"}, "Run", "lib/def.go").ID
	for !slices.Contains(calls, libID) {
		ev := next()
		if filepath.Base(ev.Path) == "use.go" {
			calls = useCalls(ev)
		}
	}
	// A later write is delivered after anything still pending from the
	// writes above, so once it arrives every delivery decision is final.
	write("lib/sentinel.go", "package lib\nfunc Sentinel() {}\n")
	for !delivered["lib/sentinel.go"] {
		next()
	}

	for dir, typ := range pkgs {
		id := semsourceast.NewScopedCodeEntity(auth, "golang", "w", semsourceast.TypeMethod, []string{typ}, "Run", defFile[dir]).ID
		if named, got := slices.Contains(calls, id), delivered[defFile[dir]]; named != got {
			t.Errorf("%s: caller names %s = %v, but its definition delivered = %v", dir, id, named, got)
		}
	}
	if !delivered["lib/def.go"] {
		t.Error("the ordinary package's definition was not delivered; the control is vacuous")
	}
}

// useCalls returns the call targets of the function Use in a watch event.
func useCalls(ev handler.ChangeEvent) []string {
	var calls []string
	for _, e := range ev.Entities {
		for _, edge := range e.Edges {
			if e.Instance == "Use" && edge.EdgeType == "calls" {
				calls = append(calls, edge.ToHint)
			}
		}
	}
	return calls
}
