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

// Review finding 1 (PR #726): an absolute baseUrl or target names a place
// outside this checkout, so an in-repo decoy at the same relative path must
// not be bound.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsAbsoluteStaysExternal(t *testing.T) {
	app := "import { helper } from '@/m';\nfunction run() { helper(); }\n"
	for name, cfg := range map[string]string{
		"absolute target":  `{"compilerOptions": {"paths": {"@/*": ["/outside/*"]}}}`,
		"absolute baseUrl": `{"compilerOptions": {"baseUrl": "/outside", "paths": {"@/*": ["*"]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			ents := parseTree(t, map[string]string{
				"tsconfig.json": cfg,
				"outside/m.ts":  "export function helper() {}\n",
				"src/app.ts":    app,
			})
			assertCallsExactly(t, ents, "run", "external:@/m.helper")
		})
	}
}

// Review finding 2 (PR #726): equally long wildcard prefixes tie, and the first
// declared wins (TypeScript 5.9 resolveModuleName picks a/m-end.ts here, and
// b/m.ts with the order reversed). Repeated fresh parses catch map-order
// randomness.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsTieKeepsDeclarationOrder(t *testing.T) {
	cases := []struct{ cfg, want string }{
		{`{"compilerOptions": {"paths": {"@/*": ["./a/*"], "@/*-end": ["./b/*"]}}}`, "a/m-end.ts"},
		{`{"compilerOptions": {"paths": {"@/*-end": ["./b/*"], "@/*": ["./a/*"]}}}`, "b/m.ts"},
	}
	for _, tc := range cases {
		for i := 0; i < 20; i++ {
			ents := parseTree(t, map[string]string{
				"tsconfig.json": tc.cfg,
				"a/m-end.ts":    "export function helper() {}\n",
				"b/m.ts":        "export function helper() {}\n",
				"app.ts":        "import { helper } from '@/m-end';\nfunction run() { helper(); }\n",
			})
			assertCallsExactly(t, ents, "run", helperID(tc.want))
		}
	}
}

// Review finding 3 (PR #726): `*` is substituted before the path is
// normalized, and the ID is built from the same normalized path that was
// probed.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsSubstituteBeforeNormalizing(t *testing.T) {
	files := map[string]string{
		"a/m.ts":     "export function helper() {}\n",
		"a/dir/m.ts": "export function helper() {}\n",
	}
	cases := []struct{ cfg, spec, want string }{
		{`{"compilerOptions": {"paths": {"@/*": ["./a/*/../m"]}}}`, "@/dir/sub", "a/dir/m.ts"},
		{`{"compilerOptions": {"paths": {"@/*": ["./a/*"]}}}`, "@/dir/../m", "a/m.ts"},
	}
	for _, tc := range cases {
		tree := map[string]string{
			"tsconfig.json": tc.cfg,
			"app.ts":        "import { helper } from '" + tc.spec + "';\nfunction run() { helper(); }\n",
		}
		for k, v := range files {
			tree[k] = v
		}
		assertCallsExactly(t, parseTree(t, tree), "run", helperID(tc.want))
	}
}

// Review finding 4 (PR #726): a target that names a source file is that file;
// a competing double-extension file is never bound.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsExplicitFileTarget(t *testing.T) {
	for _, cfg := range []string{
		`{"compilerOptions": {"paths": {"@/*": ["./a/*.ts"]}}}`,
		`{"compilerOptions": {"paths": {"@/m": ["./a/m.ts"]}}}`,
	} {
		ents := parseTree(t, map[string]string{
			"tsconfig.json": cfg,
			"a/m.ts":        "export function helper() {}\n",
			"a/m.ts.ts":     "export function helper() {}\n",
			"app.ts":        "import { helper } from '@/m';\nfunction run() { helper(); }\n",
		})
		assertCallsExactly(t, ents, "run", helperID("a/m.ts"))
	}
}

// Review round 2, finding 1 (PR #726): a substitution that yields an absolute
// path names a file outside this checkout; the in-repo decoy is not bound.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestTSConfigPathsAbsoluteAfterSubstitutionStaysExternal(t *testing.T) {
	cases := []struct{ cfg, spec string }{
		{`{"compilerOptions": {"baseUrl": ".", "paths": {"*": ["*"]}}}`, "/outside/m"},
		{`{"compilerOptions": {"paths": {"@/*": ["*"]}}}`, "@//outside/m"},
	}
	for _, tc := range cases {
		ents := parseTree(t, map[string]string{
			"tsconfig.json": tc.cfg,
			"outside/m.ts":  "export function helper() {}\n",
			"src/app.ts":    "import { helper } from '" + tc.spec + "';\nfunction run() { helper(); }\n",
		})
		assertCallsExactly(t, ents, "run", "external:"+tc.spec+".helper")
	}
}

// Review round 2, finding 4 (PR #726): `$lib/m.ts` names src/lib/m.ts or
// nothing; a competing src/lib/m.ts.ts is never bound.
//
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestLibAliasExplicitFile(t *testing.T) {
	app := "import { helper } from '$lib/m.ts';\nfunction run() { helper(); }\n"
	ents := parseTree(t, map[string]string{
		"svelte.config.js": "export default {};\n",
		"src/lib/m.ts":     "export function helper() {}\n",
		"src/lib/m.ts.ts":  "export function helper() {}\n",
		"src/app.ts":       app,
	})
	assertCallsExactly(t, ents, "run", helperID("src/lib/m.ts"))
	ents = parseTree(t, map[string]string{
		"svelte.config.js": "export default {};\n",
		"src/lib/m.ts.ts":  "export function helper() {}\n",
		"src/app.ts":       app,
	})
	assertCallsExactly(t, ents, "run", "external:$lib/m.ts.helper")
}
