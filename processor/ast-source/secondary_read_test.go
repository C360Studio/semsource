package astsource

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/testutil"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// importCase is a source file that resolves a call through a second file.
// target holds the second file, or the files of its directory, keyed by path
// relative to the root; link names what is a symbolic link when target lives
// outside the root; edge is the call edge resolution yields when target is a
// regular part of the root.
type importCase struct {
	name, lang, parse string
	inside, target    map[string]string
	link, edge        string
}

var importCases = []importCase{
	{
		name: "typescript module", lang: "typescript", parse: "main.ts",
		inside: map[string]string{"main.ts": "import { secret } from './leak';\nexport function run() { secret(); }\n"},
		target: map[string]string{"leak.ts": "// " + testutil.OutsideMarker + "\nexport function secret() {}\n"},
		link:   "leak.ts", edge: "acme.test.proj.typescript.function.leak-ts-secret",
	},
	{
		name: "python module", lang: "python", parse: "main.py",
		inside: map[string]string{"main.py": "from leak import secret\n\ndef run():\n    secret()\n"},
		target: map[string]string{"leak.py": "# " + testutil.OutsideMarker + "\ndef secret():\n    pass\n"},
		link:   "leak.py", edge: "acme.test.proj.python.function.leak-py-secret",
	},
	{
		name: "java class", lang: "java", parse: "Main.java",
		inside: map[string]string{"Main.java": "class Main {\n  void run() { Leak.secret(); }\n}\n"},
		target: map[string]string{"Leak.java": "// " + testutil.OutsideMarker + "\nclass Leak {\n  static void secret() {}\n}\n"},
		link:   "Leak.java", edge: "acme.test.proj.java.method.Leak-java-Leak-secret-b33946",
	},
	{
		name: "go package directory", lang: "go", parse: "main.go",
		inside: map[string]string{
			"go.mod":  "module example.com/app\n\ngo 1.21\n",
			"main.go": "package main\n\nimport \"example.com/app/lib\"\n\nfunc run() { lib.Secret() }\n",
		},
		target: map[string]string{"lib/lib.go": "// " + testutil.OutsideMarker + "\npackage lib\n\nfunc Secret() {}\n"},
		link:   "lib", edge: "acme.test.proj.golang.function.lib-lib-go-Secret",
	},
	{
		name: "go module file", lang: "go", parse: "main.go",
		inside: map[string]string{
			"main.go":    "package main\n\nimport \"example.com/leak/lib\"\n\nfunc run() { lib.Secret() }\n",
			"lib/lib.go": "package lib\n\nfunc Secret() {}\n",
		},
		target: map[string]string{"go.mod": "// " + testutil.OutsideMarker + "\nmodule example.com/leak\n\ngo 1.21\n"},
		link:   "go.mod", edge: "acme.test.proj.golang.function.lib-lib-go-Secret",
	},
}

// writeTree writes files under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// callEdges returns the objects of the result's call edges.
func callEdges(result *semsourceast.ParseResult) map[string]bool {
	edges := map[string]bool{}
	for _, tr := range result.AllTriples() {
		if obj, ok := tr.Object.(string); ok && tr.Predicate == "code.relationship.calls" {
			edges[obj] = true
		}
	}
	return edges
}

func parseOne(t *testing.T, lang, root, file string) *semsourceast.ParseResult {
	t.Helper()
	parser, err := semsourceast.DefaultRegistry.CreateParser(lang, entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
	if err != nil {
		t.Fatalf("create parser: %v", err)
	}
	result, err := parser.ParseFile(context.Background(), filepath.Join(root, file))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return result
}

// TestParseFile_ResolvesNoImportThroughALinkThatLeavesTheRoot: a module,
// class, package directory or go.mod that an admitted file depends on, and
// that is a symbolic link resolving outside the root, is never read while
// resolving the file's imports and calls: it contributes no call edge and
// nothing of its content. The same file as a regular part of the root yields
// the edge, so its absence is the boundary, not a resolution gap.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestParseFile_ResolvesNoImportThroughALinkThatLeavesTheRoot(t *testing.T) {
	for _, tc := range importCases {
		t.Run(tc.name, func(t *testing.T) {
			regular := t.TempDir()
			writeTree(t, regular, tc.inside)
			writeTree(t, regular, tc.target)
			if !callEdges(parseOne(t, tc.lang, regular, tc.parse))[tc.edge] {
				t.Fatalf("with the target inside the root, the call edge %s is missing", tc.edge)
			}

			base := t.TempDir()
			root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
			writeTree(t, root, tc.inside)
			writeTree(t, outside, tc.target)
			if err := os.Symlink(filepath.Join(outside, tc.link), filepath.Join(root, tc.link)); err != nil {
				t.Fatal(err)
			}
			result := parseOne(t, tc.lang, root, tc.parse)
			if callEdges(result)[tc.edge] {
				t.Errorf("a call edge was resolved through the outward link: %s", tc.edge)
			}
			testutil.AssertNothingFromOutside(t, result, outside)
		})
	}
}

// TestParseFile_DropsADefinitionReplacedByALinkThatLeavesTheRoot: the C
// definition index re-reads an indexed file when it changes. A file replaced
// by a symbolic link out of the root is dropped from the index, not read, so
// a call that resolved to it no longer does.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestParseFile_DropsADefinitionReplacedByALinkThatLeavesTheRoot(t *testing.T) {
	base := t.TempDir()
	root, outside := filepath.Join(base, "root"), filepath.Join(base, "outside")
	writeTree(t, root, map[string]string{
		"main.c": "void secret(void);\n\nvoid hello(void) { secret(); }\n",
		"def.c":  "void secret(void) {}\n",
	})
	writeTree(t, outside, map[string]string{"def.c": "/* " + testutil.OutsideMarker + " */\nvoid secret(void) {}\n"})
	parser, err := semsourceast.DefaultRegistry.CreateParser("c", entityid.Authority{Org: "acme", Platform: "test"}, "proj", root)
	if err != nil {
		t.Fatal(err)
	}
	const edge = "acme.test.proj.c.function.def-c-secret"
	parse := func() *semsourceast.ParseResult {
		t.Helper()
		result, err := parser.ParseFile(context.Background(), filepath.Join(root, "main.c"))
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		return result
	}
	if !callEdges(parse())[edge] {
		t.Fatalf("with def.c a regular file, the call edge %s is missing", edge)
	}

	if err := os.Remove(filepath.Join(root, "def.c")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "def.c"), filepath.Join(root, "def.c")); err != nil {
		t.Fatal(err)
	}
	if callEdges(parse())[edge] {
		t.Errorf("the call still resolves to %s, read through the outward link", edge)
	}
}
