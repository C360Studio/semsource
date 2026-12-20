package ast

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// Every parser's walk takes its own files and leaves Cargo's output out; an
// untagged target is an ordinary directory.
// spec: rust-symbol-extraction / Cargo build output is not source
// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestParseDirectory_OwnFilesOutsideCargoOutput(t *testing.T) {
	for _, tc := range []struct{ lang, ext, main, gen string }{
		{"rust", ".rs", "mod target;\npub fn run() { target::f(); }", "pub fn f() {}"},
		{"go", ".go", "package main\n\nfunc main() {}\n", "package gen\n\nfunc F() {}\n"},
		{"typescript", ".ts", "import { f } from '../target/wasm32/gen';\nexport function run() { f(); }\n", "export function f() {}\n"},
		{"python", ".py", "from target.wasm32.gen import f\n\n\ndef run():\n    f()\n", "def f():\n    pass\n"},
		{"svelte", ".svelte", "<script>\n  let a = 1;\n</script>\n", "<script>\n  let b = 1;\n</script>\n"},
		{"java", ".java", "class Main {}\n", "class Gen {}\n"},
		{"c", ".c", "void run(void) {}\n", "void f(void) {}\n"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			root := t.TempDir()
			module := "src/target/mod" + tc.ext
			for rel, content := range map[string]string{
				"Cargo.toml":                  "[package]\nname = \"app\"\nedition = \"2021\"\n",
				"README.md":                   "# App\n\n```rust\nfn example() {}\n```\n",
				"src/lib" + tc.ext:            tc.main,
				module:                        tc.gen,
				"target/CACHEDIR.TAG":         "Signature: 8a477f597d28d172789f06886806bc55",
				"target/wasm32/gen" + tc.ext:  tc.gen,
				"target/debug/out/x" + tc.ext: tc.gen,
			} {
				path := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			parser, err := semsourceast.DefaultRegistry.CreateParser(tc.lang, entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
			if err != nil {
				t.Fatal(err)
			}
			results, err := parseDirectory(context.Background(), parser, tc.lang, root)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"src/lib" + tc.ext, module}
			if tc.lang == "java" {
				want = want[:1] // this parser skips every target by name
			}
			var files, calls []string
			ids := map[string]bool{}
			for _, r := range results {
				files = append(files, filepath.ToSlash(r.Path))
				for _, e := range r.Entities {
					ids[e.ID] = true
					calls = append(calls, e.Calls...)
				}
			}
			slices.Sort(files)
			if !slices.Equal(files, want) {
				t.Errorf("parsed %v, want %v", files, want)
			}
			for _, to := range calls {
				if !ids[to] && !strings.HasPrefix(to, "external:") {
					t.Errorf("a call to %s, which nothing emitted", to)
				}
			}
			if tc.lang == "rust" && len(calls) != 1 {
				t.Errorf("run calls %v, want the module's f", calls)
			}
		})
	}
}

// A Rust lookup follows the seed's own directory rule.
// spec: code-call-graph / Rust calls link only where the path names the function
func TestParseDirectory_RustLookupsFollowTheWalk(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"lib.rs":        "mod vendor;\nfn run() { vendor::f(); }",
		"vendor/mod.rs": "pub fn f() {}",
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
	results, err := parseDirectory(context.Background(), parser, "rust", root)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		for _, e := range r.Entities {
			if len(e.Calls) > 0 {
				t.Errorf("%s calls %v under a directory the walk skips", e.Name, e.Calls)
			}
		}
	}
}
