package svelte

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// componentOf parses rel under root and returns its component entity.
func componentOf(t *testing.T, p *Parser, root, rel string) *ast.CodeEntity {
	t.Helper()
	res, err := p.ParseFile(context.Background(), filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entities {
		if e.Type == ast.TypeComponent {
			return e
		}
	}
	t.Fatalf("%s: no component entity", rel)
	return nil
}

// spec: code-reference-resolution / Reference edges resolve to the definition's entity ID
// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestComponentUseLinksToTheImportedComponent(t *testing.T) {
	const button = `<script>export let label;</script><button>{label}</button>`
	root := writeTree(t, map[string]string{
		"ui/svelte.config.js":                    `export default {};`,
		"ui/src/lib/components/Button.svelte":    button,
		"ui/src/lib/components/Card.svelte":      button,
		"ui/src/lib/components/Panel.svelte":     button,
		"ui/src/lib/components/Recursive.svelte": `<script>import Recursive from './Recursive.svelte';</script><Recursive />`,
		"ui/src/routes/App.svelte": `<script lang="ts">
	import Button from '$lib/components/Button.svelte';
	import Box from '../lib/components/Card.svelte';
	import { Dialog } from 'bits-ui';
	import Missing from './Missing.svelte';
	import Outside from '../../../Outside.svelte';
	import { Panel } from '$lib/components/Panel.svelte';
</script>
<Button label="x" /><Box><Dialog /></Box><Missing /><Outside /><Panel /><Button />`,
		"Outside.svelte": button,
	})
	p := NewParser(testAuthority("acme"), "github.com/acme/ui", filepath.Join(root, "ui"))
	declared := func(rel string) string {
		return componentOf(t, p, filepath.Join(root, "ui"), rel).ID
	}
	buttonID := declared("src/lib/components/Button.svelte")
	cardID := declared("src/lib/components/Card.svelte")

	app := componentOf(t, p, filepath.Join(root, "ui"), "src/routes/App.svelte")
	want := []string{buttonID, cardID}
	if len(app.References) != len(want) || app.References[0] != want[0] || app.References[1] != want[1] {
		// The package tag, the missing file, the file above the root and the
		// named import of a .svelte module must give no edge.
		t.Fatalf("references = %v, want %v", app.References, want)
	}

	rec := componentOf(t, p, filepath.Join(root, "ui"), "src/lib/components/Recursive.svelte")
	if len(rec.References) != 1 || rec.References[0] != rec.ID {
		t.Fatalf("self-render references = %v, want [%s]", rec.References, rec.ID)
	}
}

// spec: code-reference-resolution / Unresolvable references never produce a wrong edge
func TestComponentUseWithoutAScriptLinksNothing(t *testing.T) {
	root := writeTree(t, map[string]string{
		"Button.svelte": `<button />`,
		"A.svelte":      `<script>import Button from './Button.svelte';</script><Button />`,
		"B.svelte":      `<Button />`,
	})
	p := NewParser(testAuthority("acme"), "github.com/acme/ui", root)
	// A's import bindings must not leak into B, which has no script.
	if a := componentOf(t, p, root, "A.svelte"); len(a.References) != 1 {
		t.Fatalf("A references = %v, want one", a.References)
	}
	if b := componentOf(t, p, root, "B.svelte"); len(b.References) != 0 {
		t.Fatalf("B references = %v, want none", b.References)
	}
}

// spec: code-reference-resolution / Cross-file references resolve per-language to the defining file
func TestComponentUseSeesBothScriptBlocks(t *testing.T) {
	root := writeTree(t, map[string]string{
		"Button.svelte":      `<button />`,
		"ModuleFirst.svelte": `<script module>export const title = "Home";</script><script>import Button from './Button.svelte';</script><Button />`,
		"LegacyModule.svelte": `<script context="module">export const prerender = true;</script>
<script lang="ts">import Button from './Button.svelte';</script><Button />`,
		"InstanceFirst.svelte": `<script>let n = 0;</script><script module>import Button from './Button.svelte';</script><Button />`,
	})
	p := NewParser(testAuthority("acme"), "github.com/acme/ui", root)
	buttonID := componentOf(t, p, root, "Button.svelte").ID
	for _, rel := range []string{"ModuleFirst.svelte", "LegacyModule.svelte", "InstanceFirst.svelte"} {
		c := componentOf(t, p, root, rel)
		if len(c.References) != 1 || c.References[0] != buttonID {
			t.Errorf("%s references = %v, want [%s]", rel, c.References, buttonID)
		}
	}
}
