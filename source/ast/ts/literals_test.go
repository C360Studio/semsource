package ts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// parseLiterals parses src as the named file and returns each entity's
// recorded literals keyed "type:name" (the file entity under "file").
func parseLiterals(t *testing.T, name, src string) map[string][]string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := NewParser(testAuthority("test-org"), "test-project", dir).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	got := make(map[string][]string)
	for _, e := range result.Entities {
		key := string(e.Type) + ":" + e.Name
		if e.Type == ast.TypeFile {
			key = "file"
		}
		got[key] = e.Literals
	}
	return got
}

func assertLiterals(t *testing.T, got map[string][]string, key string, want ...string) {
	t.Helper()
	v, ok := got[key]
	if !ok {
		keys := make([]string, 0, len(got))
		for k := range got {
			keys = append(keys, k)
		}
		t.Fatalf("no entity %q; have %v", key, keys)
	}
	if len(want) == 0 && len(v) == 0 {
		return
	}
	if !reflect.DeepEqual(v, want) {
		t.Errorf("%s literals = %q, want %q", key, v, want)
	}
}

// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_DeclarationsHoldTheirOwn(t *testing.T) {
	got := parseLiterals(t, "api.ts", `import { x } from "./x";
export { y } from "./y";

export const TRIPLES_ENDPOINT = "/graph/triples";
const fetchRuns = async () => fetch('/runs');

export function deriveRunStatuses(s: string) {
	if (s === "agent.run.approval-pending") { return "pending"; }
	const inner = () => "agent.run.approval-pending";
	return "done";
}

export class Api {
	base = "/api";
	handler = () => "field-arrow";
	constructor() { this.token = "ctor"; }
	load() { return fetch('/runs'); }
	static make() { return "static"; }
}

interface Headers { "content-type": string; mode: "cors" | 'no-cors' }
type Phase = "ready" | "seeding";
enum Kind { A = "a", B = "b" }

app.get("/health", () => "ok");
if (dev) { console.log("dev-only"); }
`)
	assertLiterals(t, got, "const:TRIPLES_ENDPOINT", "/graph/triples")
	assertLiterals(t, got, "function:fetchRuns", "/runs")
	assertLiterals(t, got, "function:deriveRunStatuses", "agent.run.approval-pending", "pending", "done")
	assertLiterals(t, got, "class:Api", "/api", "field-arrow", "ctor")
	assertLiterals(t, got, "method:load", "/runs")
	assertLiterals(t, got, "method:make", "static")
	assertLiterals(t, got, "interface:Headers", "content-type", "cors", "no-cors")
	assertLiterals(t, got, "type:Phase", "ready", "seeding")
	assertLiterals(t, got, "enum:Kind", "a", "b")
	// Top-level statements outside every declaration; never an import or
	// re-export specifier, never a declaration's literal again.
	assertLiterals(t, got, "file", "/health", "ok", "dev-only")
}

// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_TemplatesAndEscapes(t *testing.T) {
	got := parseLiterals(t, "tpl.ts", "export function route(base: string, q: string) { return `${base}/flowbuilder/flows`; }\n"+
		"export function query(base: string, q: string) { return `${base}/graph/triples?${q}`; }\n"+
		"export function nested(a: string) { return `x-${a ? \"yes\" : `inner`}-y`; }\n"+
		"export const plain = `plain\\n`;\n"+
		"export const quote = 'it\\'s';\n"+
		"export const hex = \"\\x41\\u0042\\u{1F600}\";\n"+
		"export const pair = \"\\uD83D\\uDE00\";\n"+
		"export const lone = \"\\uD83D!\";\n"+
		"export const unknown = \"\\q\";\n"+
		"export const cont = \"a\\\nb\";\n")
	assertLiterals(t, got, "function:route", "/flowbuilder/flows")
	// The query-suffix limit (D2): the part is not the bare route.
	assertLiterals(t, got, "function:query", "/graph/triples?")
	assertLiterals(t, got, "function:nested", "x-", "yes", "inner", "-y")
	assertLiterals(t, got, "const:plain", "plain\n")
	assertLiterals(t, got, "const:quote", "it's")
	assertLiterals(t, got, "const:hex", "AB\U0001F600")
	assertLiterals(t, got, "const:pair", "\U0001F600")
	assertLiterals(t, got, "const:lone") // a lone surrogate is dropped, never U+FFFD
	assertLiterals(t, got, "const:unknown", "q")
	assertLiterals(t, got, "const:cont", "ab")
}

// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_DestructuredBindingsHoldOwnDefaults(t *testing.T) {
	got := parseLiterals(t, "props.ts", `export let { endpoint = "/runs", title = "Runs" } = props();
export const { a: renamed = "r", nested: { deep = "d" } = {}, plain } = load("shared");
export const [first = "f", second] = ["x"];
`)
	assertLiterals(t, got, "var:endpoint", "/runs")
	assertLiterals(t, got, "var:title", "Runs")
	assertLiterals(t, got, "const:renamed", "r", "shared")
	assertLiterals(t, got, "const:deep", "d", "shared")
	assertLiterals(t, got, "const:plain", "shared")
	assertLiterals(t, got, "const:first", "f", "x")
	assertLiterals(t, got, "const:second", "x")
}

// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_BoundedAndDeduplicated(t *testing.T) {
	var b strings.Builder
	b.WriteString("export function many() {\n")
	fmt.Fprintf(&b, "\tuse(%q);\n", strings.Repeat("x", 201))
	b.WriteString("\tuse(\"v0\");\n")
	for i := 0; i < 70; i++ {
		fmt.Fprintf(&b, "\tuse(\"v%d\");\n", i)
	}
	b.WriteString("}\n")
	got := parseLiterals(t, "many.js", b.String())["function:many"]
	if len(got) != ast.MaxLiteralsPerSymbol || got[0] != "v0" || got[63] != "v63" {
		t.Errorf("got %d literals %q..., want v0..v63", len(got), got[:min(3, len(got))])
	}
}

// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_JavaScriptFile(t *testing.T) {
	got := parseLiterals(t, "server.js", `const express = require("express");
app.get("/api/flows", handler);
export default { route: "/default" };
`)
	assertLiterals(t, got, "const:express", "express")
	assertLiterals(t, got, "file", "/api/flows", "/default")
}

// Round 1 finding 1: a typed pattern's annotation describes single bindings,
// so a sibling never receives another binding's literal types.
// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_TypedDestructuringSharesOnlyTheInitializer(t *testing.T) {
	got := parseLiterals(t, "typed.ts", `export let { mode = "light", title = "Hello" }: { mode?: "light" | "dark"; title?: string } = props("init");
`)
	assertLiterals(t, got, "var:mode", "light", "init")
	assertLiterals(t, got, "var:title", "Hello", "init")
}

// Round 1 finding 2: a class decorator under an export, and a method decorator
// in either grammar shape (TS: a sibling before the method; JS: nested in it).
// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_DecoratorsGoToWhatTheyDecorate(t *testing.T) {
	src := `@Controller("/api") export class Api {
	@Get("/runs") load() { return "ok"; }
	@Field("fd") x = 1;
	/* c */ @Get("/c") // between
	commented() {}
}
`
	for _, name := range []string{"api.ts", "api.tsx", "api.js", "api.jsx"} {
		t.Run(name, func(t *testing.T) {
			got := parseLiterals(t, name, src)
			assertLiterals(t, got, "class:Api", "/api", "fd")
			assertLiterals(t, got, "method:load", "/runs", "ok")
			assertLiterals(t, got, "method:commented", "/c")
			assertLiterals(t, got, "file")
		})
	}
}

// Round 1 finding 3: JSX decodes character references in a quoted attribute;
// a JavaScript string keeps &amp; as text.
// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_JSXAttributeCharacterReferences(t *testing.T) {
	src := `export const C = () => <a href="/path?s=a&amp;q=b&#38;r=c&#x26;t=d" />;
export const plain = "a&amp;b";
`
	for _, name := range []string{"c.tsx", "c.jsx", "c.js"} {
		t.Run(name, func(t *testing.T) {
			got := parseLiterals(t, name, src)
			assertLiterals(t, got, "function:C", "/path?s=a&q=b&r=c&t=d")
			assertLiterals(t, got, "const:plain", "a&amp;b")
		})
	}
}

// Round 1 finding 4: a template's physical CRLF or CR evaluates to LF; an
// explicit \r escape keeps its CR.
// spec: code-reference-resolution / TypeScript, JavaScript and Svelte symbols record their string literals
func TestLiterals_TemplateLineBreaksAreLF(t *testing.T) {
	src := "export const q = `select\r\nfrom`;\r\n" +
		"export function r(x) { return `a\r\n${x}\rb`; }\r\n" +
		"export const e = `x\\r\\ny`;\r\n"
	for _, name := range []string{"q.ts", "q.js"} {
		t.Run(name, func(t *testing.T) {
			got := parseLiterals(t, name, src)
			assertLiterals(t, got, "const:q", "select\nfrom")
			assertLiterals(t, got, "function:r", "a\n", "\nb")
			assertLiterals(t, got, "const:e", "x\r\ny")
		})
	}
}
