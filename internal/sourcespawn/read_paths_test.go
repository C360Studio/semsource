package sourcespawn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// TestReadPathsIsWhatEachBuilderReads: for every source type configuration
// accepts, with both path fields set, the local directories in the built
// component configs are exactly the entry's ReadPaths.
//
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestReadPathsIsWhatEachBuilderReads(t *testing.T) {
	const one, two, three = "/local/one", "/local/two", "/local/three"
	want := map[string][]string{
		"git": {one}, "repo": {one}, "ast": {one},
		"docs": {two, three}, "config": {two, three}, "image": {two, three}, "video": {two, three}, "audio": {two, three},
		"url": nil, "s3": nil,
	}
	for _, kind := range config.SourceTypes() {
		t.Run(kind, func(t *testing.T) {
			src := config.SourceEntry{Type: kind, Path: one, Paths: []string{two, three}, Language: "go",
				URLs: []string{"https://example.com/a"}, Bucket: "bucket"}
			expect, known := want[kind]
			if !known {
				t.Fatalf("source type %q has no expectation: say what it reads here and in ReadPaths", kind)
			}
			if got := src.ReadPaths(); !slices.Equal(got, expect) {
				t.Errorf("ReadPaths = %v, want %v", got, expect)
			}
			slices.Sort(expect)
			if got := localPaths(t, src); !slices.Equal(got, expect) {
				t.Errorf("the built components read %v, want %v", got, expect)
			}
		})
	}
	for _, kind := range []string{"git", "repo"} {
		t.Run(kind+" by URL", func(t *testing.T) {
			src := config.SourceEntry{Type: kind, URL: "https://example.com/acme/app.git", Branch: "main", Paths: []string{two}, Language: "go"}
			if got := src.ReadPaths(); got != nil {
				t.Errorf("ReadPaths = %v, want none", got)
			}
			if got := localPaths(t, src); got != nil {
				t.Errorf("the built components read %v, want nothing the entry names", got)
			}
		})
	}
}

// localPaths is every string under /local in the components src builds.
func localPaths(t *testing.T, src config.SourceEntry) []string {
	t.Helper()
	built, err := Build(src, Options{Org: "acme", WorkspaceDir: "/workspace", skipRemoteResolution: true})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.HasPrefix(v, "/local/") {
				out = append(out, v)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for _, e := range v {
				walk(e)
			}
		}
	}
	for _, cc := range built {
		var fields any
		if err := json.Unmarshal(cc.Config, &fields); err != nil {
			t.Fatal(err)
		}
		walk(fields)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// TestReadPathsOfAMultiBranchSource: a multi-branch repo discovers branches in
// Path, and no branch it expands to reads the ignored Paths.
//
// spec: source-lifecycle / A source admitted over HTTP or MCP is checked again at every boot
func TestReadPathsOfAMultiBranchSource(t *testing.T) {
	checkout, _ := gitCheckout(t, "init")
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Rename(checkout, repo); err != nil {
		t.Fatal(err)
	}
	src := config.SourceEntry{Type: "repo", Path: repo, Paths: []string{"/local/ignored"}, Branches: []string{"*"}, Language: "go"}
	if got := src.ReadPaths(); !slices.Equal(got, []string{repo}) {
		t.Errorf("ReadPaths = %v, want %s", got, repo)
	}
	expanded, err := config.ExpandRepoSources(t.Context(), []config.SourceEntry{src}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(expanded.Watchers) != 1 || expanded.Watchers[0].RepoPath != repo {
		t.Fatalf("watchers = %+v, want one on %s", expanded.Watchers, repo)
	}
	if len(expanded.Sources) == 0 {
		t.Fatal("no branch was expanded")
	}
	for _, child := range expanded.Sources {
		if slices.Contains(child.ReadPaths(), "/local/ignored") {
			t.Errorf("a branch source reads the ignored field: %+v", child)
		}
	}
}
