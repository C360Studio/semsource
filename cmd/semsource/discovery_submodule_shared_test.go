package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/sourcespawn"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// The two parent pairs that built one submodule instance name before #914
// and that `semsource validate` admits: a fork and its upstream cloned side
// by side under one folder name, each a git source with its own url; and two
// git sources of different folders declaring one project.
const (
	pairFolder  = "one folder name"
	pairProject = "one project"
	// pairRelative is pairProject run from upstream's checkout, declared as
	// path "." beside "../app-fork": stored roots carry no checkout prefix
	// (review round 1).
	pairRelative = "one project, upstream at ."
	// pairWorktree runs from the fork's checkout, declared as path ".",
	// with upstream a linked worktree of it at ".worktrees/review", one
	// project: the stored roots lie inside the receiving checkout (review
	// round 2).
	pairWorktree = "one project, upstream a linked worktree"
	// pairWorktreeAbs is pairWorktree declared by absolute paths.
	pairWorktreeAbs = "one project, upstream a linked worktree, absolute"
)

var (
	pairs        = []string{pairFolder, pairProject}
	upgradePairs = []string{pairFolder, pairProject, pairRelative, pairWorktree, pairWorktreeAbs}
)

// sharedFixture is two clones of the pin fixture's parent declared as git
// sources of one pair.
type sharedFixture struct {
	*pinFixture
	pair           string
	upstream, fork string
	forkFirst      bool
	dropUpstream   bool
	forkProject    string // set: the fork declares this project
	log            bytes.Buffer
}

// newSharedFixture clones the fork with lib at v1 and upstream with lib at
// v2.
func newSharedFixture(t *testing.T, pair string, forkFirst bool) *sharedFixture {
	t.Helper()
	root := t.TempDir()
	s := &sharedFixture{pinFixture: newPinFixture(t), pair: pair, forkFirst: forkFirst,
		upstream: filepath.Join(root, "upstream", "app"), fork: filepath.Join(root, "fork", "app")}
	if pair != pairFolder {
		s.upstream, s.fork = filepath.Join(root, "app"), filepath.Join(root, "app-fork")
	}
	s.clone(t, s.fork, true)
	s.moveLib(t, s.v2)
	s.clone(t, s.upstream, true)
	if pair == pairRelative {
		t.Chdir(s.upstream)
		s.upstream, s.fork = ".", filepath.Join("..", "app-fork")
	}
	return s
}

// clone replaces dir with a fresh clone of p, recursive or plain.
func (s *sharedFixture) clone(t *testing.T, dir string, recursive bool) {
	t.Helper()
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"clone", "-q"}
	if recursive {
		args = append(args, "--recurse-submodules")
	}
	subGit(t, filepath.Dir(dir), append(args, s.p, dir)...)
}

// declared is the two sources in the fixture's order, without upstream once
// it is dropped.
func (s *sharedFixture) declared() []config.SourceEntry {
	entry := func(dir, url string) config.SourceEntry {
		e := config.SourceEntry{Type: "git", Path: dir, Languages: []string{"go"}}
		switch s.pair {
		case pairProject:
			e.Project = "app"
		case pairRelative:
			e.Project, e.URL = "app", url
		case pairWorktree, pairWorktreeAbs:
			e.Project = "app"
		default:
			e.URL = url
		}
		return e
	}
	up, fork := entry(s.upstream, "https://example.com/acme/app"), entry(s.fork, "https://example.com/fork/app")
	if s.forkProject != "" {
		fork.Project = s.forkProject
	}
	out := []config.SourceEntry{up, fork}
	if s.forkFirst {
		out = []config.SourceEntry{fork, up}
	}
	if s.dropUpstream {
		out = []config.SourceEntry{fork}
	}
	return out
}

// boot runs boot-time discovery over the declared sources and returns each
// one's submodule watch by checkout.
func (s *sharedFixture) boot(t *testing.T, store *reconcileStore) map[string]sourcemanifest.DiscoveryWatch {
	t.Helper()
	s.log.Reset()
	watches, err := admitDiscovered(context.Background(), &config.Config{Namespace: "acme"},
		&config.ExpandResult{Declared: s.declared()}, semconfig.ComponentConfigs{}, store,
		slog.New(slog.NewTextHandler(&s.log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]sourcemanifest.DiscoveryWatch{}
	for _, w := range watches {
		out[w.RepoPath] = w
	}
	return out
}

// linkAt is the components configured for sha whose stored root is dir's
// link rel.
func linkAt(t *testing.T, store *reconcileStore, dir, rel, sha string) linkState {
	t.Helper()
	root := filepath.Join(dir, filepath.FromSlash(rel))
	out := linkState{}
	for name, cc := range store.components {
		roots, err := sourcespawn.ComponentRoots(name, cc)
		if err != nil || len(roots) != 1 || roots[0] != root {
			continue
		}
		c := string(cc.Config)
		if !strings.Contains(c, `"`+sha[:12]+`"`) && !strings.Contains(c, "-"+sha[:12]+`"`) {
			continue
		}
		if prev, dup := out[cc.Name]; dup {
			t.Fatalf("%s: two %s components at %s: %s and %s", root, cc.Name, sha[:12], prev.name, name)
		}
		out[cc.Name] = linkComponent{name, cc.Enabled, c}
	}
	return out
}

// removeKinds disables the named kinds of ls as runtime removals do.
func removeKinds(t *testing.T, store *reconcileStore, ls linkState, kinds ...string) {
	t.Helper()
	for _, k := range kinds {
		if err := sourcespawn.Remove(context.Background(), nameOf(ls, k), store); err != nil {
			t.Fatal(err)
		}
	}
}

// wantQuietRestart checks a boot writes nothing.
func (s *sharedFixture) wantQuietRestart(t *testing.T, step string, store *reconcileStore) {
	t.Helper()
	store.puts, store.dels = nil, nil
	s.boot(t, store)
	if len(store.puts)+len(store.dels) != 0 {
		t.Errorf("%s: a second boot wrote puts=%v deletes=%v; want none", step, store.puts, store.dels)
	}
}

// legacyize rewrites the store to what a boot before #914 left: every
// submodule name built from the parent slug of today (readable part, hash)
// renamed to the readable part alone, so the two parents' names collapse
// into one, stored with upstream's config (upstream listed last wrote last),
// in the components, the record and the manifest's sources.
func (s *sharedFixture) legacyize(t *testing.T, store *reconcileStore) {
	t.Helper()
	slugs := map[string]string{} // today's suffix prefix -> the legacy one
	for _, src := range s.declared() {
		readable := entityid.SystemSlug(src.Path)
		if src.Project != "" {
			readable = entityid.SystemSlug(src.Project)
		}
		slugs["via-"+uniqueParentSlug(readable, src.URL+src.Path)+"-"] = "via-" + readable + "-"
	}
	rename := func(n string) string {
		for now, legacy := range slugs {
			if strings.Contains(n, now) {
				return strings.Replace(n, now, legacy, 1)
			}
		}
		return n
	}
	underUpstream := func(name string, cc types.ComponentConfig) bool {
		roots, err := sourcespawn.ComponentRoots(name, cc)
		return err == nil && len(roots) == 1 && within(roots[0], s.upstream)
	}
	out := semconfig.ComponentConfigs{}
	for name, cc := range store.components {
		legacy := rename(name)
		if have, dup := out[legacy]; dup && underUpstream(legacy, have) {
			continue
		}
		out[legacy] = cc
	}
	m := manifestOf(t, store)
	for i, r := range m.Discovered {
		var names []string
		for _, n := range r.Components {
			names = append(names, rename(n))
		}
		slices.Sort(names)
		m.Discovered[i].Components = slices.Compact(names)
	}
	var sources []sourcemanifest.ManifestSource
	seen := map[string]int{}
	for _, src := range m.Sources {
		src.InstanceSuffix = rename(src.InstanceSuffix)
		k := src.Type + " " + src.InstanceSuffix
		if i, dup := seen[k]; dup && src.InstanceSuffix != "" {
			if within(src.Path+strings.Join(src.Paths, ""), s.upstream) {
				sources[i] = src
			}
			continue
		}
		seen[k] = len(sources)
		sources = append(sources, src)
	}
	m.Sources = sources
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	manifest := out["source-manifest"]
	manifest.Config = raw
	out["source-manifest"] = manifest
	store.components = out
}

// TestSubmoduleNamesPerParent: two parents that built one submodule instance
// name before #914 each build their own now, the same entity-ID inputs
// (project and version) under both, and the names hold across restarts.
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestSubmoduleNamesPerParent(t *testing.T) {
	for _, pair := range pairs {
		t.Run(pair, func(t *testing.T) {
			s := newSharedFixture(t, pair, false)
			s.clone(t, s.fork, true) // both at v2
			store := newPinStore(t)
			s.boot(t, store)
			up, fork := linkAt(t, store, s.upstream, "lib", s.v2), linkAt(t, store, s.fork, "lib", s.v2)
			wantLink(t, "upstream", up, s.v2)
			wantLink(t, "fork", fork, s.v2)
			for _, k := range allKinds {
				if up[k].name == fork[k].name {
					t.Errorf("%s: both parents build %s", k, up[k].name)
				}
			}
			var upAST, forkAST struct{ Project, Version string }
			for _, c := range []struct {
				raw string
				to  *struct{ Project, Version string }
			}{{up["ast-source"].config, &upAST}, {fork["ast-source"].config, &forkAST}} {
				var cfg struct {
					WatchPaths []struct {
						Project string `json:"project"`
						Version string `json:"version"`
					} `json:"watch_paths"`
				}
				if err := json.Unmarshal([]byte(c.raw), &cfg); err != nil || len(cfg.WatchPaths) != 1 {
					t.Fatalf("ast config %s: %v", c.raw, err)
				}
				c.to.Project, c.to.Version = cfg.WatchPaths[0].Project, cfg.WatchPaths[0].Version
			}
			if upAST != forkAST || upAST.Version != s.v2[:12] {
				t.Errorf("ast identity inputs upstream %+v, fork %+v; want equal at version %s", upAST, forkAST, s.v2[:12])
			}
			s.wantQuietRestart(t, "names", store)
		})
	}
}

// TestUniqueParentSlug pins the slug over literals: the readable part, then
// the first 8 hex of the SHA-256 of the source key, from
// `printf '%s' <key> | shasum -a 256`.
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestUniqueParentSlug(t *testing.T) {
	for _, tc := range []struct{ readable, key, want string }{
		{"app", "https://example.com/acme/app/work/upstream/app", "app-d825be24"},
		{"app", "https://example.com/fork/app/work/fork/app", "app-657db31b"},
		{"app", "/work/app", "app-70467eff"},
		{"app", "/work/app-fork", "app-26d8e7bb"},
	} {
		if got := uniqueParentSlug(tc.readable, tc.key); got != tc.want {
			t.Errorf("uniqueParentSlug(%q, %q) = %q; want %q", tc.readable, tc.key, got, tc.want)
		}
	}
}

// TestSubmoduleRemovalPerParent: a fork's runtime removal stays the fork's
// across its move to upstream's pin, in either order, while upstream keeps
// its components enabled and reports nothing removed; and the two #913
// edges (#914 comment) hold in the steady state: the removal is carried when
// upstream is absent at the move (checkout missing, or source dropped), and
// an emptied fork tree reports lib removed, so the runtime check, which
// drops a removed path's changes, reports no pending added for it.
//
// spec: source-discovery / Each parent source owns its submodule instance names
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalPerParent(t *testing.T) {
	for _, pair := range pairs {
		for _, forkFirst := range []bool{false, true} {
			for _, tc := range []struct {
				name string
				off  []string
			}{{"one kind", []string{"ast-source"}}, {"all kinds", allKinds}} {
				t.Run(fmt.Sprintf("%s/forkFirst=%v/%s", pair, forkFirst, tc.name), func(t *testing.T) {
					s := newSharedFixture(t, pair, forkFirst)
					store := newPinStore(t)
					s.boot(t, store)
					old := linkAt(t, store, s.fork, "lib", s.v1)
					removeKinds(t, store, old, tc.off...)

					s.clone(t, s.fork, true) // the fork catches up to v2
					ws := s.boot(t, store)
					wantLink(t, "fork", linkAt(t, store, s.fork, "lib", s.v2), s.v2, tc.off...)
					wantLink(t, "upstream", linkAt(t, store, s.upstream, "lib", s.v2), s.v2)
					for _, k := range tc.off {
						if _, ok := store.components[nameOf(old, k)]; ok {
							t.Errorf("the fork's old %s %s is still in the configuration", k, nameOf(old, k))
						}
					}
					if len(ws[s.upstream].Removed) != 0 {
						t.Errorf("upstream Removed = %v; want none", ws[s.upstream].Removed)
					}
					if ws[s.fork].Removed["lib"] != (len(tc.off) == len(allKinds)) {
						t.Errorf("fork Removed = %v", ws[s.fork].Removed)
					}
					if strings.Contains(s.log.String(), "shared by several parent sources") {
						t.Errorf("a boot warned of a shared name:\n%s", s.log.String())
					}
					s.wantQuietRestart(t, "after the move", store)
				})
			}
		}
	}
}

// TestSubmoduleRemovalOtherParentAbsent is #913 edge 1 in the steady state.
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestSubmoduleRemovalOtherParentAbsent(t *testing.T) {
	for _, pair := range pairs {
		for _, absent := range []string{"checkout missing", "source dropped"} {
			t.Run(pair+"/"+absent, func(t *testing.T) {
				s := newSharedFixture(t, pair, true)
				s.clone(t, s.fork, true) // both at v2
				store := newPinStore(t)
				s.boot(t, store)
				old := linkAt(t, store, s.fork, "lib", s.v2)
				removeKinds(t, store, old, allKinds...)
				if absent == "checkout missing" {
					if err := os.RemoveAll(s.upstream); err != nil {
						t.Fatal(err)
					}
				} else {
					s.dropUpstream = true
				}
				v3 := s.addPin(t, "v3")
				s.moveLib(t, v3)
				s.clone(t, s.fork, true)
				ws := s.boot(t, store)
				wantLink(t, "moved", linkAt(t, store, s.fork, "lib", v3), v3, allKinds...)
				for _, k := range allKinds {
					if _, ok := store.components[nameOf(old, k)]; ok {
						t.Errorf("the fork's old %s is still in the configuration", k)
					}
				}
				if !ws[s.fork].Removed["lib"] {
					t.Errorf("fork Removed = %v; want lib", ws[s.fork].Removed)
				}
				s.wantQuietRestart(t, "moved", store)
			})
		}
	}
}

// TestSubmoduleRemovalEmptiedTreePerParent is #913 edge 2 in the steady
// state: deinit, a boot, init, a restart.
//
// spec: source-discovery / Each parent source owns its submodule instance names
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestSubmoduleRemovalEmptiedTreePerParent(t *testing.T) {
	for _, pair := range pairs {
		t.Run(pair, func(t *testing.T) {
			s := newSharedFixture(t, pair, true)
			s.clone(t, s.fork, true)
			store := newPinStore(t)
			s.boot(t, store)
			old := linkAt(t, store, s.fork, "lib", s.v2)
			removeKinds(t, store, old, allKinds...)

			subGit(t, s.fork, "submodule", "deinit", "-q", "--all", "-f")
			ws := s.boot(t, store)
			if !ws[s.fork].Removed["lib"] {
				t.Errorf("deinit: fork Removed = %v; want lib", ws[s.fork].Removed)
			}
			if !recordHolds(t, store, nameOf(old, "ast-source")) {
				t.Error("deinit: the fork's held names left the record")
			}
			wantLink(t, "deinit, upstream", linkAt(t, store, s.upstream, "lib", s.v2), s.v2)

			subGit(t, s.fork, "submodule", "update", "-q", "--init", "--recursive")
			ws = s.boot(t, store)
			wantLink(t, "after init", linkAt(t, store, s.fork, "lib", s.v2), s.v2, allKinds...)
			if !ws[s.fork].Removed["lib"] {
				t.Errorf("after init: fork Removed = %v; want lib", ws[s.fork].Removed)
			}
			s.wantQuietRestart(t, "after init", store)
		})
	}
}

// refresh brings dir to p's head with its submodules initialized: a fresh
// recursive clone, or for the worktree pair, whose fork holds the linked
// worktree, a pull.
func (s *sharedFixture) refresh(t *testing.T, dir string) {
	t.Helper()
	if !worktreePair(s.pair) {
		s.clone(t, dir, true)
		return
	}
	subGit(t, dir, "pull", "-q", "--ff-only")
	subGit(t, dir, "submodule", "update", "-q", "--init", "--recursive")
}

// addPin commits a new version of sub and returns its SHA, fetched into p's
// lib checkout so moveLib can reach it.
func (s *sharedFixture) addPin(t *testing.T, name string) string {
	t.Helper()
	subWrite(t, filepath.Join(s.sub, name+".md"), name+"\n")
	subGit(t, s.sub, "add", ".")
	subGit(t, s.sub, "commit", "-q", "-m", name)
	subGit(t, filepath.Join(s.p, "lib"), "fetch", "-q", "origin")
	return subGit(t, s.sub, "rev-parse", "HEAD")
}

// upgraded is a fixture whose store holds what a boot before #914 left for
// both parents at one pin: one shared name per kind for lib and a/sub-b,
// stored with upstream's roots, the given link's kinds removed.
func upgraded(t *testing.T, pair, rel string, off ...string) (*sharedFixture, *reconcileStore, linkState) {
	t.Helper()
	s := newSharedFixture(t, pair, true) // fork first, upstream last
	s.clone(t, s.fork, true)             // both at v2
	if worktreePair(pair) {
		if pair == pairWorktree {
			t.Chdir(s.fork)
			s.fork = "."
		}
		s.upstream = filepath.Join(s.fork, ".worktrees", "review")
		subGit(t, s.fork, "worktree", "add", "-q", "--detach", s.upstream, "HEAD")
		subGit(t, s.upstream, "submodule", "update", "-q", "--init", "--recursive")
	}
	store := newPinStore(t)
	s.boot(t, store)
	s.legacyize(t, store)
	sha := s.v2
	if rel == "a/sub-b" {
		sha = s.v1
	}
	shared := linkAt(t, store, s.upstream, rel, sha)
	if len(shared) != len(allKinds) {
		t.Fatalf("legacy fixture: %s = %+v; want one shared name per kind rooted at upstream", rel, shared)
	}
	if len(linkAt(t, store, s.fork, rel, sha)) != 0 {
		t.Fatalf("legacy fixture: the fork still has its own %s names", rel)
	}
	removeKinds(t, store, shared, off...)
	return s, store, shared
}

// wantGone checks no name of ls is in the configuration.
func wantGone(t *testing.T, step string, store *reconcileStore, ls linkState) {
	t.Helper()
	for _, k := range allKinds {
		if _, ok := store.components[nameOf(ls, k)]; ok {
			t.Errorf("%s: the shared %s %s is still in the configuration", step, k, nameOf(ls, k))
		}
	}
}

// TestSubmoduleUpgradeKeepsRemovals: the first boot after #914 renames a
// shared name per parent and keeps its state, for both pairs, with upstream
// present, with upstream dropped and the fork's pin moved, and with
// upstream's checkout missing; a shared name that was enabled is renamed
// enabled. Each is followed by a boot that writes nothing.
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestSubmoduleUpgradeKeepsRemovals(t *testing.T) {
	for _, pair := range upgradePairs {
		t.Run(pair+"/upstream present", func(t *testing.T) {
			s, store, shared := upgraded(t, pair, "lib", allKinds...)
			ws := s.boot(t, store)
			wantLink(t, "fork", linkAt(t, store, s.fork, "lib", s.v2), s.v2, allKinds...)
			wantLink(t, "upstream", linkAt(t, store, s.upstream, "lib", s.v2), s.v2, allKinds...)
			wantGone(t, "upgrade", store, shared)
			if !ws[s.fork].Removed["lib"] || !ws[s.upstream].Removed["lib"] {
				t.Errorf("Removed fork=%v upstream=%v; want lib in both", ws[s.fork].Removed, ws[s.upstream].Removed)
			}
			s.wantQuietRestart(t, "upgrade", store)
		})
		for _, tc := range []struct {
			name string
			off  []string
		}{{"one kind", []string{"ast-source"}}, {"all kinds", allKinds}} {
			t.Run(pair+"/upstream dropped, pin moved/"+tc.name, func(t *testing.T) {
				s, store, shared := upgraded(t, pair, "lib", tc.off...)
				s.dropUpstream = true
				v3 := s.addPin(t, "v3")
				s.moveLib(t, v3)
				s.refresh(t, s.fork)
				ws := s.boot(t, store)
				wantLink(t, "fork", linkAt(t, store, s.fork, "lib", v3), v3, tc.off...)
				wantGone(t, "upgrade", store, shared)
				if ws[s.fork].Removed["lib"] != (len(tc.off) == len(allKinds)) {
					t.Errorf("fork Removed = %v", ws[s.fork].Removed)
				}
				s.wantQuietRestart(t, "upgrade", store)
			})
		}
		if pair == pairFolder {
			// The fork's project changes at the upgrade: its old names carry no
			// suffix of its slug now, so only the shared folder name maps the
			// stored upstream root onto the fork (design D3 step 1).
			t.Run(pair+"/upstream dropped, fork project renamed", func(t *testing.T) {
				s, store, shared := upgraded(t, pair, "lib", allKinds...)
				s.dropUpstream, s.forkProject = true, "renamed"
				ws := s.boot(t, store)
				wantLink(t, "fork", linkAt(t, store, s.fork, "lib", s.v2), s.v2, allKinds...)
				wantGone(t, "upgrade", store, shared)
				if !ws[s.fork].Removed["lib"] {
					t.Errorf("fork Removed = %v; want lib", ws[s.fork].Removed)
				}
				s.wantQuietRestart(t, "upgrade", store)
			})
		}
		t.Run(pair+"/upstream checkout missing", func(t *testing.T) {
			if pair == pairRelative {
				t.Skip("upstream's checkout is the working directory")
			}
			if worktreePair(pair) {
				t.Skip("a missing linked worktree is the dropped case")
			}
			s, store, shared := upgraded(t, pair, "lib", allKinds...)
			if err := os.RemoveAll(s.upstream); err != nil {
				t.Fatal(err)
			}
			ws := s.boot(t, store)
			wantLink(t, "fork", linkAt(t, store, s.fork, "lib", s.v2), s.v2, allKinds...)
			if !ws[s.fork].Removed["lib"] {
				t.Errorf("fork Removed = %v; want lib", ws[s.fork].Removed)
			}
			// Upstream awaits its checkout and keeps what it recorded.
			for _, k := range allKinds {
				if c, ok := store.components[nameOf(shared, k)]; !ok || c.Enabled || !recordHolds(t, store, nameOf(shared, k)) {
					t.Errorf("the shared %s was not kept disabled and recorded for upstream", k)
				}
			}
			s.wantQuietRestart(t, "upgrade", store)
		})
		t.Run(pair+"/enabled", func(t *testing.T) {
			s, store, shared := upgraded(t, pair, "lib")
			s.boot(t, store)
			wantLink(t, "fork", linkAt(t, store, s.fork, "lib", s.v2), s.v2)
			wantLink(t, "upstream", linkAt(t, store, s.upstream, "lib", s.v2), s.v2)
			wantGone(t, "upgrade", store, shared)
			s.wantQuietRestart(t, "upgrade", store)
		})
	}
}

// TestSubmoduleUpgradeKeepsRemovalOfEmptiedLink: a shared removed name whose
// fork tree is empty at the upgrade boot, upstream dropped, is held at the
// fork's own path, reported removed (so a runtime init shows nothing pending
// for it), and carried at the restart after init; for a direct link (deinit)
// and for a nested link beneath an empty one (plain clone, recursive init).
//
// spec: source-discovery / Each parent source owns its submodule instance names
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestSubmoduleUpgradeKeepsRemovalOfEmptiedLink(t *testing.T) {
	for _, pair := range upgradePairs {
		for _, rel := range []string{"lib", "a/sub-b"} {
			t.Run(pair+"/"+rel, func(t *testing.T) {
				s, store, shared := upgraded(t, pair, rel, allKinds...)
				s.dropUpstream = true
				switch {
				case rel == "lib", worktreePair(pair):
					// deinit empties a too, which hides a/sub-b.
					subGit(t, s.fork, "submodule", "deinit", "-q", "--all", "-f")
				default:
					s.clone(t, s.fork, false)
				}
				ws := s.boot(t, store)
				for _, k := range allKinds {
					if c, ok := store.components[nameOf(shared, k)]; !ok || c.Enabled || !recordHolds(t, store, nameOf(shared, k)) {
						t.Errorf("empty: the shared %s was not held disabled and recorded", k)
					}
				}
				if !ws[s.fork].Removed[rel] || (rel == "a/sub-b" && ws[s.fork].Removed["a"]) {
					t.Errorf("empty: fork Removed = %v; want %s (and never a)", ws[s.fork].Removed, rel)
				}

				subGit(t, s.fork, "submodule", "update", "-q", "--init", "--recursive")
				sha := s.v2
				if rel == "a/sub-b" {
					sha = s.v1
				}
				ws = s.boot(t, store)
				wantLink(t, "after init", linkAt(t, store, s.fork, rel, sha), sha, allKinds...)
				wantGone(t, "after init", store, shared)
				if !ws[s.fork].Removed[rel] {
					t.Errorf("after init: fork Removed = %v; want %s", ws[s.fork].Removed, rel)
				}
				s.wantQuietRestart(t, "after init", store)
			})
		}
	}
}

// TestLegacySuffixMapping pins D3 step 2 over literals: a stored root's
// whole-segment tail that is a listed link, or lies beneath a listed empty
// link, maps when its full legacy suffix ends the name and it is the only
// such tail.
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestLegacySuffixMapping(t *testing.T) {
	fp := filepath.FromSlash
	o := &discoveryOwner{root: fp("/w/app-fork"), legacy: "app", links: []string{"lib", "a", "x/lib"},
		empty: []string{fp("/w/app-fork/a")}}
	for _, tc := range []struct{ name, root, want string }{
		{"ast-source-p-0123-via-app-lib", "/w/app/lib", "/w/app-fork/lib"},
		{"ast-source-p-0123-via-app-x-lib", "/w/app/x/lib", "/w/app-fork/x/lib"},
		// A descendant of the empty link a, which the inventory cannot list.
		{"doc-source-p-0123-via-app-a-sub-b", "/w/app/a/sub-b", "/w/app-fork/a/sub-b"},
		// No tail is a listed link or beneath an empty one.
		{"ast-source-p-0123-via-app-other", "/w/app/other", ""},
		// A listed tail whose suffix the name does not carry.
		{"ast-source-p-0123-via-zzz-lib", "/w/app/lib", ""},
	} {
		if got := o.byLegacySuffix(tc.name, fp(tc.root)); got != fp(tc.want) {
			t.Errorf("byLegacySuffix(%s, %s) = %q; want %q", tc.name, tc.root, got, tc.want)
		}
	}
	// Two tails of one root whose legacy suffixes both end the name.
	amb := &discoveryOwner{root: fp("/w/app-fork"), legacy: "app", links: []string{"lib", "via-app/lib"}}
	if got := amb.byLegacySuffix("ast-source-p-via-app-via-app-lib", fp("/w/app/via-app/lib")); got != "" {
		t.Errorf("ambiguous tails mapped to %q; want none", got)
	}
}

// TestWithinWorkingDirectory pins the segment rule for a parent declared as
// ".", whose cleaned roots carry no checkout prefix (review round 1).
//
// spec: source-discovery / Each parent source owns its submodule instance names
func TestWithinWorkingDirectory(t *testing.T) {
	fp := filepath.FromSlash
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"lib", true},
		{"a/sub-b", true},
		{".", true},
		{"..", false},
		{"../app-fork/lib", false},
		{"/w/app/lib", false},
		{"..lib", true}, // a folder named "..lib", not a climb
	} {
		if got := within(fp(tc.path), "."); got != tc.want {
			t.Errorf("within(%q, \".\") = %v; want %v", tc.path, got, tc.want)
		}
	}
}

// worktreePair reports whether pair's upstream is a linked worktree nested in
// the fork's checkout.
func worktreePair(pair string) bool { return pair == pairWorktree || pair == pairWorktreeAbs }
