package ts

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// helperID is the entity ID ts.Parser gives `export function helper()` in rel,
// built independently of the import being tested.
func helperID(rel string) string {
	return ast.NewCodeEntity(testAuthority("acme"), "typescript", "test", ast.TypeFunction, "helper", rel).ID
}

// The #704 shape: ui/src/lib/api/workbench.ts calls parseSourceManifest
// imported from $lib/contracts/sourceManifest, under ui/svelte.config.js.
// Wrong behavior (main): the call is an external: marker.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
// spec: code-call-graph / TypeScript and Svelte emit deterministic call edges
func TestLibAliasCallResolvesUnderSvelteConfig(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"ui/svelte.config.js":                    "export default {};\n",
		"ui/tsconfig.json":                       `{"extends": "./.svelte-kit/tsconfig.json"}`,
		"ui/src/lib/contracts/sourceManifest.ts": "export function parseSourceManifest(x) { return x; }\n",
		"ui/src/lib/api/workbench.ts": "import { parseSourceManifest } from \"$lib/contracts/sourceManifest\";\n" +
			"export function loadInventory(b) { return parseSourceManifest(b); }\n",
	})
	assertCallsExactly(t, ents, "loadInventory",
		entityNamed(t, ents, "parseSourceManifest").ID)
}

// `$lib` alone names src/lib's index module.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestLibAliasBareResolvesToIndex(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"svelte.config.js":   "export default {};\n",
		"src/lib/index.ts":   "export function helper() {}\n",
		"src/routes/page.ts": "import { helper } from '$lib';\nfunction run() { helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", helperID("src/lib/index.ts"))
}

// A tsconfig with comments and trailing commas maps @app/* under baseUrl; both
// an extends target and a call resolve through it.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsResolveExtendsAndCall(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"tsconfig.json": `{
  // comment with "quotes" and a /* inside
  "compilerOptions": {
    /* block */ "baseUrl": "./src",
    "paths": { "@app/*": ["app/*",], },
  },
}`,
		"src/app/base.ts": "export class Base {}\nexport function helper() {}\n",
		"src/x/client.ts": "import { Base, helper } from '@app/base';\n" +
			"export class Derived extends Base {}\nfunction run() { helper(); }\n",
	})
	derived := entityNamed(t, ents, "Derived")
	if base := entityNamed(t, ents, "Base"); len(derived.Extends) != 1 || derived.Extends[0] != base.ID {
		t.Errorf("Derived extends = %v, want [%s]", derived.Extends, base.ID)
	}
	assertCallsExactly(t, ents, "run", helperID("src/app/base.ts"))
}

// An exact pattern wins over a wildcard; without baseUrl targets are relative
// to the config's own directory (web/), not the source root.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsExactPatternBeatsWildcard(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"web/tsconfig.json": `{"compilerOptions": {"paths": {"util": ["exact/util"], "*": ["wild/*"]}}}`,
		"web/exact/util.ts": "export function helper() {}\n",
		"web/wild/util.ts":  "export function helper() {}\n",
		"web/src/m.ts":      "import { helper } from 'util';\nfunction run() { helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", helperID("web/exact/util.ts"))
}

// The longest matching prefix wins, whatever the map order.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsLongestPrefixWins(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"tsconfig.json":   `{"compilerOptions": {"paths": {"@/*": ["short/*"], "@/deep/*": ["long/*"]}}}`,
		"short/deep/m.ts": "export function helper() {}\n",
		"long/m.ts":       "export function helper() {}\n",
		"app.ts":          "import { helper } from '@/deep/m';\nfunction run() { helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", helperID("long/m.ts"))
}

// A missing first target falls through to the next one.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsTriesTargetsInOrder(t *testing.T) {
	ents := parseTree(t, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"paths": {"#/*": ["missing/*", "found/*"]}}}`,
		"found/m.ts":    "export function helper() {}\n",
		"app.ts":        "import { helper } from '#/m';\nfunction run() { helper(); }\n",
	})
	assertCallsExactly(t, ents, "run", helperID("found/m.ts"))
}

// Guards: every unresolved alias keeps today's external: marker and never
// becomes an in-tree edge.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestUnresolvedAliasesStayExternal(t *testing.T) {
	const app = "import { helper } from '$lib/m';\nfunction run() { helper(); }\n"
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"no svelte.config", map[string]string{
			"src/lib/m.ts": "export function helper() {}\n",
			"src/app.ts":   app,
		}, "external:$lib/m.helper"},
		{"missing $lib target", map[string]string{
			"svelte.config.js": "export default {};\n",
			"src/app.ts":       app,
		}, "external:$lib/m.helper"},
		{"paths target outside the root", map[string]string{
			"tsconfig.json": `{"compilerOptions": {"paths": {"$lib/*": ["../outside/*"]}}}`,
			"src/app.ts":    app,
		}, "external:$lib/m.helper"},
		{"unmatched alias", map[string]string{
			"tsconfig.json": `{"compilerOptions": {"paths": {"@app/*": ["src/*"]}}}`,
			"src/m.ts":      "export function helper() {}\n",
			"src/app.ts":    app,
		}, "external:$lib/m.helper"},
		{"unparsable tsconfig", map[string]string{
			"tsconfig.json": `{"compilerOptions": {"paths": {"$lib/*": ["src/*"]}`,
			"src/m.ts":      "export function helper() {}\n",
			"src/app.ts":    app,
		}, "external:$lib/m.helper"},
		{"a look-alike of $lib", map[string]string{
			"svelte.config.js": "export default {};\n",
			"src/lib/foo/m.ts": "export function helper() {}\n",
			"src/app.ts":       "import { helper } from '$libfoo/m';\nfunction run() { helper(); }\n",
		}, "external:$libfoo/m.helper"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertCallsExactly(t, parseTree(t, tc.files), "run", tc.want)
		})
	}
}

// Guard: a svelte.config.js above the source root is not this source's
// project, so `$lib` does not resolve through it.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestLibAliasIgnoresSvelteConfigAboveRoot(t *testing.T) {
	outer := writeTree(t, map[string]string{
		"svelte.config.js":  "export default {};\n",
		"src/lib/m.ts":      "export function helper() {}\n",
		"src/routes/m.ts":   "export function helper() {}\n",
		"src/routes/app.ts": "import { helper } from '$lib/m';\nfunction run() { helper(); }\n",
	})
	root := filepath.Join(outer, "src", "routes")
	res, err := NewParser(testAuthority("acme"), "test", root).ParseFile(context.Background(), filepath.Join(root, "app.ts"))
	if err != nil {
		t.Fatal(err)
	}
	assertCallsExactly(t, res.Entities, "run", "external:$lib/m.helper")
}

// An edited tsconfig.json is read again on the next parse: the alias config is
// memoized per parsed file, not per parser.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsReReadOnNextParse(t *testing.T) {
	root := writeTree(t, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"paths": {"#/*": ["one/*"]}}}`,
		"one/m.ts":      "export function helper() {}\n",
		"two/m.ts":      "export function helper() {}\n",
		"app.ts":        "import { helper } from '#/m';\nfunction run() { helper(); }\n",
	})
	p := NewParser(testAuthority("acme"), "test", root)
	parse := func() []*ast.CodeEntity {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, "app.ts"))
		if err != nil {
			t.Fatal(err)
		}
		return res.Entities
	}
	assertCallsExactly(t, parse(), "run", helperID("one/m.ts"))
	if err := os.WriteFile(filepath.Join(root, "tsconfig.json"), []byte(`{"compilerOptions": {"paths": {"#/*": ["two/*"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	assertCallsExactly(t, parse(), "run", helperID("two/m.ts"))
}

// Each want is derived by hand: a comment becomes one space (a line comment
// keeps its newline), and a comma followed only by spaces or comments before
// } or ] is dropped where it stood.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestStripJSONC(t *testing.T) {
	cases := map[string]string{
		`{"a": "x//y", "b": "/*z*/"}`: `{"a": "x//y", "b": "/*z*/"}`,
		"{\"a\": 1, // c\n}":          "{\"a\": 1 \n}",
		`{"a": [1, 2 , ], /* c */ }`:  `{"a": [1, 2  ]   }`,
		`{"a": "q\"//", "b": 2}`:      `{"a": "q\"//", "b": 2}`,
		"{\"a\": 1 /* unterminated":   "{\"a\": 1 ",
	}
	for in, want := range cases {
		if got := string(stripJSONC([]byte(in))); got != want {
			t.Errorf("stripJSONC(%q) = %q, want %q", in, got, want)
		}
	}
}
