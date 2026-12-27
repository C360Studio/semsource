package sourcespawn

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/config"
	githandler "github.com/c360studio/semsource/handler/git"
)

// unreachableURL names a host that cannot resolve (.invalid, RFC 2606), so a
// verdict reached for it proves the check contacted no remote.
const unreachableURL = "https://git.example.invalid/acme/app"

// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestCheckDeclaredBranches(t *testing.T) {
	t.Parallel()
	repo := func(branch string) config.SourceEntry {
		return config.SourceEntry{Type: "repo", URL: unreachableURL, Branch: branch}
	}
	git := func(branch string) config.SourceEntry {
		return config.SourceEntry{Type: "git", URL: unreachableURL, Branch: branch}
	}
	multi := config.SourceEntry{Type: "repo", URL: unreachableURL, Branches: []string{"main", "feature/*"}}
	cases := []struct {
		name    string
		sources []config.SourceEntry
		// want lists what the refusal must name; nil means admitted.
		want []string
	}{
		{"two repo entries on main and feature/b", []config.SourceEntry{repo("main"), repo("feature/b")},
			[]string{`repo source ` + unreachableURL + ` (branch "main")`, `repo source ` + unreachableURL + ` (branch "feature/b")`, "git-source-git-example-invalid-acme-app"}},
		{"two git entries on main and feature/b", []config.SourceEntry{git("main"), git("feature/b")},
			[]string{`git source ` + unreachableURL + ` (branch "main")`, `(branch "feature/b")`}},
		{"a multi-branch clone and a git entry on feature/b", []config.SourceEntry{multi, git("feature/b")},
			[]string{"the clone of multi-branch repo source " + unreachableURL + " (no declared branch)", `(branch "feature/b")`}},
		{"a multi-branch clone and a repo entry on its default main", []config.SourceEntry{multi, repo("main")},
			[]string{"(no declared branch)", `repo source ` + unreachableURL + ` (branch "main")`}},
		{"an unset and a set branch differ", []config.SourceEntry{repo(""), repo("main")},
			[]string{`(no declared branch)`, `(branch "main")`}},
		{"one branch listed twice", []config.SourceEntry{repo("main"), repo("main")}, nil},
		{"a repo and a git entry on one branch", []config.SourceEntry{repo("main"), git("main")}, nil},
		{"a multi-branch clone and a repo entry with no branch", []config.SourceEntry{multi, repo("")}, nil},
		{"two multi-branch sources of one URL", []config.SourceEntry{multi, multi}, nil},
		{"an entry with a path has its own checkout", []config.SourceEntry{repo("main"),
			{Type: "git", URL: unreachableURL, Path: "/srv/app-feature", Branch: "feature/b"}}, nil},
		{"a local multi-branch source has no clone", []config.SourceEntry{repo("main"),
			{Type: "repo", Path: "/srv/app", Branches: []string{"feature/*"}}}, nil},
		{"SSH and HTTPS spellings of one repository on different branches share the checkout", []config.SourceEntry{repo("main"),
			{Type: "git", URL: "git@git.example.invalid:acme/app.git", Branch: "feature/b"}},
			[]string{`repo source ` + unreachableURL + ` (branch "main")`, `git source git@git.example.invalid:acme/app.git (branch "feature/b")`, "checkout git-example-invalid-acme-app"}},
		{"a host spelled in another case shares the checkout", []config.SourceEntry{multi,
			{Type: "git", URL: "https://Git.Example.invalid/acme/app", Branch: "feature/b"}},
			[]string{"(no declared branch)", `(branch "feature/b")`, "checkout git-example-invalid-acme-app"}},
		{"SSH and HTTPS spellings on one branch", []config.SourceEntry{repo("main"),
			{Type: "git", URL: "git@git.example.invalid:acme/app.git", Branch: "main"}}, nil},
		{"different repositories", []config.SourceEntry{repo("main"),
			{Type: "repo", URL: "https://git.example.invalid/acme/other", Branch: "feature/b"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CheckDeclaredBranches(tc.sources, collisionOpts)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if CodeOf(err) != CodeValidationFailed {
				t.Fatalf("err = %v, want %s", err, CodeValidationFailed)
			}
			for _, w := range append(tc.want, "list only the non-default branches in one repo source's branches") {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal %q does not name %q", err, w)
				}
			}
		})
	}
}

// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestAddWithChecker_BranchOverADiscoveredClone(t *testing.T) {
	t.Parallel()
	// skipRemoteResolution keeps the add offline; the held clone is stored
	// with the default branch resolved, as a boot's Build stores it.
	opts := Options{Org: "acme", skipRemoteResolution: true}
	clone := planned(t, config.SourceEntry{Type: "git", URL: unreachableURL, Branch: "main"})[0]
	seed := func(t *testing.T, owned bool) *fakeStore {
		t.Helper()
		store := newFakeStore()
		cfg := store.cfg.Get()
		cfg.Components = semconfig.ComponentConfigs{clone.Instance: clone.Config}
		if owned {
			record, _ := json.Marshal(map[string]any{"discovered": []map[string]any{
				{"parent": unreachableURL, "kind": "branch", "components": []string{clone.Instance}},
			}})
			cfg.Components["source-manifest"] = types.ComponentConfig{Type: types.ComponentTypeProcessor, Name: "source-manifest", Enabled: true, Config: record}
		}
		if err := store.cfg.Update(cfg); err != nil {
			t.Fatal(err)
		}
		return store
	}
	cases := []struct {
		name    string
		owned   bool
		add     config.SourceEntry
		refused bool
	}{
		{"explicit main over a clone stored as main", true, config.SourceEntry{Type: "git", URL: unreachableURL, Branch: "main"}, true},
		{"explicit feature/b over the clone", true, config.SourceEntry{Type: "git", URL: unreachableURL, Branch: "feature/b"}, true},
		{"a repo on feature/b over the clone", true, config.SourceEntry{Type: "repo", URL: unreachableURL, Branch: "feature/b"}, true},
		{"no branch over the clone", true, config.SourceEntry{Type: "git", URL: unreachableURL}, false},
		{"another branch over an ordinary source updates it", false, config.SourceEntry{Type: "git", URL: unreachableURL, Branch: "feature/b"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := seed(t, tc.owned)
			before := maps.Clone(store.cfg.Get().Components)
			_, err := AddWithChecker(context.Background(), tc.add, store, nil, opts)
			if !tc.refused {
				if err != nil {
					t.Fatalf("add refused: %v", err)
				}
				var got struct {
					Branch string `json:"branch"`
				}
				if err := json.Unmarshal(store.cfg.Get().Components[clone.Instance].Config, &got); err != nil {
					t.Fatal(err)
				}
				if got.Branch != tc.add.Branch {
					t.Errorf("stored branch = %q, want the add's %q", got.Branch, tc.add.Branch)
				}
				return
			}
			if CodeOf(err) != CodeValidationFailed {
				t.Fatalf("err = %v, want %s", err, CodeValidationFailed)
			}
			for _, w := range []string{clone.Instance, "the clone boot discovery owns", `branch "` + tc.add.Branch + `"`} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("refusal %q does not name %q", err, w)
				}
			}
			if len(store.puts) != 0 {
				t.Errorf("a refused add wrote %v", store.puts)
			}
			after := store.cfg.Get().Components
			if len(after) != len(before) {
				t.Errorf("components changed: %d, want %d", len(after), len(before))
			}
			for name, want := range before {
				if !after[name].Equal(want) {
					t.Errorf("%s changed by a refused add", name)
				}
			}
		})
	}
}

// TestLoneExplicitBranchSourceKeepsItsCheckoutAndIdentity: the guard changes
// nothing for a deployment whose only source of a URL declares a branch. The
// expected checkout, instance names and systems are the literal values this
// source planned before #911.
//
// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestLoneExplicitBranchSourceKeepsItsCheckoutAndIdentity(t *testing.T) {
	t.Parallel()
	src := config.SourceEntry{Type: "repo", URL: unreachableURL, Branch: "feature/b"}
	opts := Options{Org: "acme", WorkspaceDir: "/ws", skipRemoteResolution: true}
	if err := CheckDeclaredBranches([]config.SourceEntry{src}, opts); err != nil {
		t.Fatalf("lone source refused: %v", err)
	}
	if err := CheckSourceCollisions(context.Background(), []config.SourceEntry{src}, opts); err != nil {
		t.Fatalf("lone source refused: %v", err)
	}
	built, err := Build(src, opts)
	if err != nil {
		t.Fatal(err)
	}
	const slug = "git-example-invalid-acme-app"
	want := map[string]map[string]any{
		"git-source-" + slug:     {"repo_url": unreachableURL, "repo_path": "", "branch": "feature/b", "branch_slug": "", "workspace_dir": "/ws"},
		"ast-source-" + slug:     {},
		"doc-source-" + slug:     {"paths": []any{"/ws/" + slug}},
		"cfgfile-source-" + slug: {"paths": []any{"/ws/" + slug}},
	}
	if len(built) != len(want) {
		t.Fatalf("instances = %v, want %v", slices.Sorted(maps.Keys(built)), slices.Sorted(maps.Keys(want)))
	}
	for name, fields := range want {
		cc, ok := built[name]
		if !ok {
			t.Fatalf("instance %s not planned; got %v", name, slices.Sorted(maps.Keys(built)))
		}
		var got map[string]any
		if err := json.Unmarshal(cc.Config, &got); err != nil {
			t.Fatal(err)
		}
		for k, v := range fields {
			if !reflect.DeepEqual(got[k], v) {
				t.Errorf("%s %s = %#v, want %#v", name, k, got[k], v)
			}
		}
	}
	var ast struct {
		WatchPaths []struct {
			Path    string `json:"path"`
			Project string `json:"project"`
		} `json:"watch_paths"`
	}
	if err := json.Unmarshal(built["ast-source-"+slug].Config, &ast); err != nil {
		t.Fatal(err)
	}
	if len(ast.WatchPaths) != 1 || ast.WatchPaths[0].Path != "/ws/"+slug || ast.WatchPaths[0].Project != slug {
		t.Errorf("ast watch paths = %+v, want one at /ws/%s under project %s", ast.WatchPaths, slug, slug)
	}
	if got := githandler.SystemSlug(unreachableURL, "", ""); got != slug {
		t.Errorf("git system = %s, want %s", got, slug)
	}
}
