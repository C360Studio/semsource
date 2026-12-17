package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// spec: advertised-surface-coverage / README CLI examples are command-tested
func TestRemoveByIndexMutatesConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "semsource.json")
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{
		{Type: "ast", Path: "./src", Language: "go", Watch: true},
		{Type: "repo", URL: "https://github.com/org/repo", Branch: "main", Watch: true},
		{Type: "docs", Paths: []string{"docs/", "README.md"}, Watch: true},
	})

	term, out := newTestTerm("")
	if err := Remove(term, cfgPath, 1); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}

	cfg := loadConfig(t, cfgPath)
	if got := sourceTypes(cfg.Sources); !equalStrings(got, []string{"ast", "docs"}) {
		t.Fatalf("source types after remove = %v, want [ast docs]", got)
	}
	if !strings.Contains(out.String(), "Removed repo source") {
		t.Fatalf("remove output missing success message:\n%s", out.String())
	}
}

func TestRemoveInteractiveMutatesConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "semsource.json")
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{
		{Type: "ast", Path: "./src", Language: "go", Watch: true},
		{Type: "docs", Paths: []string{"docs/", "README.md"}, Watch: true},
		{Type: "url", URLs: []string{"https://api.example.com/docs"}, PollInterval: "10m"},
	})

	term, out := newTestTerm("2\n")
	if err := Remove(term, cfgPath, -1); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}

	cfg := loadConfig(t, cfgPath)
	if got := sourceTypes(cfg.Sources); !equalStrings(got, []string{"ast", "url"}) {
		t.Fatalf("source types after remove = %v, want [ast url]", got)
	}
	for _, want := range []string{"Remove a source", "Which source to remove?", "Removed docs source"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("remove output missing %q:\n%s", want, out.String())
		}
	}
}

func TestRemoveInvalidIndexDoesNotMutateConfig(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "semsource.json")
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{
		{Type: "ast", Path: "./src", Language: "go", Watch: true},
		{Type: "docs", Paths: []string{"docs/", "README.md"}, Watch: true},
	})

	term, _ := newTestTerm("")
	err := Remove(term, cfgPath, 9)
	if err == nil {
		t.Fatal("expected invalid index error")
	}
	if !strings.Contains(err.Error(), "invalid source index 10") {
		t.Fatalf("unexpected error: %v", err)
	}

	cfg := loadConfig(t, cfgPath)
	if got := sourceTypes(cfg.Sources); !equalStrings(got, []string{"ast", "docs"}) {
		t.Fatalf("source types after failed remove = %v, want [ast docs]", got)
	}
}

// TestRemoveRefusesTheOnlySource: removing it used to write "sources": [],
// which no command could load again (#465).
//
// spec: advertised-surface-coverage / README CLI examples are command-tested
func TestRemoveRefusesTheOnlySource(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		index int
	}{
		"by index":    {index: 0},
		"interactive": {input: "1\n", index: -1},
	} {
		t.Run(name, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "semsource.json")
			writeSourcesConfig(t, cfgPath, []config.SourceEntry{
				{Type: "docs", Paths: []string{"docs/"}, Watch: true},
			})
			before, err := os.ReadFile(cfgPath)
			if err != nil {
				t.Fatal(err)
			}

			term, _ := newTestTerm(tc.input)
			err = Remove(term, cfgPath, tc.index)
			if err == nil || !strings.Contains(err.Error(), "cannot remove the only source (docs)") {
				t.Fatalf("Remove = %v, want a refusal naming the only source", err)
			}
			after, err := os.ReadFile(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatalf("a refused remove rewrote the config:\n%s", after)
			}

			// The way out the message names: add the replacement, then remove.
			if err := Add(term, cfgPath, []string{"ast", "--path", "./src"}); err != nil {
				t.Fatalf("Add after the refusal: %v", err)
			}
			if err := Remove(term, cfgPath, 0); err != nil {
				t.Fatalf("Remove after adding a replacement: %v", err)
			}
			if got := sourceTypes(loadConfig(t, cfgPath).Sources); !equalStrings(got, []string{"ast"}) {
				t.Fatalf("source types = %v, want [ast]", got)
			}
		})
	}
}

func sourceTypes(sources []config.SourceEntry) []string {
	types := make([]string, 0, len(sources))
	for _, source := range sources {
		types = append(types, source.Type)
	}
	return types
}
