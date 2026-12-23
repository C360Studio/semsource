package svelte

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// svelteLiterals parses src and returns each entity's literals keyed
// "type:name"; the component entity is "component".
func svelteLiterals(t *testing.T, src string) map[string][]string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "RunList.svelte")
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
		if e.Type == ast.TypeComponent {
			key = "component"
		}
		got[key] = e.Literals
	}
	return got
}

func TestSvelteLiterals(t *testing.T) {
	for _, lang := range []string{` lang="ts"`, ``} {
		t.Run("script"+lang, func(t *testing.T) {
			got := svelteLiterals(t, `<script`+lang+`>
	import { onMount } from "svelte";
	let { endpoint = "/runs", title = "Runs" } = $props();
	const status = "agent.run.approval-pending";
	function load() { return fetch(`+"`${endpoint}/flowbuilder/flows`"+`); }
	onMount(() => fetch("/x"));
</script>

<a href="/markup">{title}</a>
`)
			want := map[string][]string{
				"var:endpoint":  {"/runs"},
				"var:title":     {"Runs"},
				"const:status":  {"agent.run.approval-pending"},
				"function:load": {"/flowbuilder/flows"},
				"component":     {"/x"}, // never the import "svelte", nor markup
			}
			for k, w := range want {
				if !reflect.DeepEqual(got[k], w) {
					t.Errorf("%s literals = %q, want %q", k, got[k], w)
				}
			}
		})
	}
}
