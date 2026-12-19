package astsource

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// The walk reads a crate's own files, a module called target included, and
// nothing under Cargo's output.
// spec: rust-symbol-extraction / Cargo build output is not source
// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestWalk_RustSkipsCargoOutput(t *testing.T) {
	if err := (&WatchPathConfig{Path: "./x", Org: "acme", Project: "proj", Languages: []string{"rust"}}).Validate(); err != nil {
		t.Fatalf("a rust watch path does not validate: %v", err)
	}
	root := t.TempDir()
	for rel, content := range map[string]string{
		"src/main.rs":                     "mod target;\nfn main() { target::f(); }",
		"src/target/mod.rs":               "pub fn f() {}",
		"target/CACHEDIR.TAG":             "Signature: 8a477f597d28d172789f06886806bc55",
		"target/debug/build/x/out/gen.rs": "pub fn generated() {}",
	} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	parser, err := semsourceast.DefaultRegistry.CreateParser("rust", entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
	if err != nil {
		t.Fatal(err)
	}
	pw := &pathWatcher{root: root, excludes: map[string]bool{}, routes: map[string]string{".rs": "rust"},
		parsers: map[string]semsourceast.FileParser{"rust": parser}}
	c := &Component{logger: slog.Default(), config: DefaultConfig()}
	c.admitLookups(pw, parser)
	results, err := c.parseDirectory(context.Background(), pw)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	var calls []string
	for _, r := range results {
		files = append(files, r.Path)
		for _, e := range r.Entities {
			calls = append(calls, e.Calls...)
		}
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"src/main.rs", "src/target/mod.rs"}) {
		t.Errorf("walked %v", files)
	}
	if !slices.Equal(calls, []string{"acme.test.proj.rust.function.src-target-mod-rs-f"}) {
		t.Errorf("calls %v", calls)
	}
}

// A module's test marker can change with no edit to its own file, so a sweep
// must see that file as changed.
// spec: rust-symbol-extraction / Rust test code is marked as test code
func TestFingerprint_CoversTheTestMarker(t *testing.T) {
	root := t.TempDir()
	parser, err := semsourceast.DefaultRegistry.CreateParser("rust", entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := filepath.Join(root, "fixtures.rs")
	if err := os.WriteFile(fixtures, []byte("pub fn f() {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	fingerprint := func(lib string) string {
		if err := os.WriteFile(filepath.Join(root, "lib.rs"), []byte(lib), 0o644); err != nil {
			t.Fatal(err)
		}
		r, err := parser.ParseFile(semsourceast.WithWalkScope(context.Background()), fixtures)
		if err != nil {
			t.Fatal(err)
		}
		return parseFingerprint(r)
	}
	plain := fingerprint("mod fixtures;")
	if fingerprint("#[cfg(test)] mod fixtures;") == plain {
		t.Error("a file that became test code keeps its fingerprint")
	}
	if fingerprint("mod fixtures; ") != plain {
		t.Error("an unrelated edit to another file changed the fingerprint")
	}
}
