package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/sourcespawn"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// sharedFixture is two clones of the pin fixture's parent with one folder
// name, upstream/app and fork/app, declared as path sources: their links
// build one submodule instance name whenever they reach one pin (#914).
type sharedFixture struct {
	*pinFixture
	upstream, fork string
	forkFirst      bool
	log            bytes.Buffer
}

// newSharedFixture clones the fork with lib at v1 and upstream with lib at
// v2, so the two start with distinct names.
func newSharedFixture(t *testing.T, forkFirst bool) *sharedFixture {
	t.Helper()
	root := t.TempDir()
	s := &sharedFixture{pinFixture: newPinFixture(t), forkFirst: forkFirst,
		upstream: filepath.Join(root, "upstream", "app"), fork: filepath.Join(root, "fork", "app")}
	s.clone(t, s.fork, true)
	s.moveLib(t, s.v2)
	s.clone(t, s.upstream, true)
	return s
}

// clone replaces dir with a fresh clone of p, recursive or plain.
func (s *sharedFixture) clone(t *testing.T, dir string, recursive bool) {
	t.Helper()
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

// boot runs boot-time discovery over both sources in the fixture's order and
// returns each one's submodule watch by checkout.
func (s *sharedFixture) boot(t *testing.T, store *reconcileStore) map[string]sourcemanifest.DiscoveryWatch {
	t.Helper()
	paths := []string{s.upstream, s.fork}
	if s.forkFirst {
		paths = []string{s.fork, s.upstream}
	}
	var declared []config.SourceEntry
	for _, p := range paths {
		declared = append(declared, config.SourceEntry{Type: "repo", Path: p, Languages: []string{"go"}})
	}
	s.log.Reset()
	watches, err := admitDiscovered(context.Background(), &config.Config{Namespace: "acme"},
		&config.ExpandResult{Declared: declared}, semconfig.ComponentConfigs{}, store,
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

// lib is the lib components configured for sha whose stored root is either
// clone's lib: a shared name stores the root of one of them.
func (s *sharedFixture) lib(t *testing.T, store *reconcileStore, sha string) linkState {
	t.Helper()
	out := linkState{}
	for name, cc := range store.components {
		roots, err := sourcespawn.ComponentRoots(name, cc)
		if err != nil || len(roots) != 1 ||
			(roots[0] != filepath.Join(s.upstream, "lib") && roots[0] != filepath.Join(s.fork, "lib")) {
			continue
		}
		c := string(cc.Config)
		if !strings.Contains(c, `"`+sha[:12]+`"`) && !strings.Contains(c, "-"+sha[:12]+`"`) {
			continue
		}
		if prev, dup := out[cc.Name]; dup {
			t.Fatalf("two %s components at %s: %s and %s", cc.Name, sha[:12], prev.name, name)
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

// wantWarned checks the boot logged the shared-name warning naming both
// parents and the names of ls of each kind given.
func (s *sharedFixture) wantWarned(t *testing.T, step string, ls linkState, kinds ...string) {
	t.Helper()
	log := s.log.String()
	for _, want := range []string{"level=WARN", "shared by several parent sources", s.upstream, s.fork} {
		if !strings.Contains(log, want) {
			t.Errorf("%s: log lacks %q:\n%s", step, want, log)
		}
	}
	for _, k := range kinds {
		if !strings.Contains(log, "component="+nameOf(ls, k)) {
			t.Errorf("%s: no warning names %s:\n%s", step, nameOf(ls, k), log)
		}
	}
}

// wantRemoved checks no watch names a removed path outside its own
// checkout, and that upstream's names lib exactly when want.
func wantRemoved(t *testing.T, step string, ws map[string]sourcemanifest.DiscoveryWatch, upstream string, want bool) {
	t.Helper()
	for repo, w := range ws {
		for rel := range w.Removed {
			if strings.HasPrefix(rel, "..") {
				t.Errorf("%s: %s Removed names %q, outside its checkout", step, repo, rel)
			}
		}
	}
	if ws[upstream].Removed["lib"] != want {
		t.Errorf("%s: upstream Removed = %v; want lib=%v", step, ws[upstream].Removed, want)
	}
}

// TestSubmoduleRemovalSharedNameEnabledWins: a fork whose removed lib moves
// to upstream's pin builds upstream's names; enabled wins, the fork's old
// disabled envelopes are left, upstream's status is untouched, the boot
// warns naming both parents, and a restart writes nothing. A runtime removal
// of the shared name then keeps it off for both, with the same warning.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
func TestSubmoduleRemovalSharedNameEnabledWins(t *testing.T) {
	for _, order := range []struct {
		name      string
		forkFirst bool
	}{{"upstream first", false}, {"fork first", true}} {
		for _, tc := range []struct {
			name string
			off  []string
		}{{"one kind removed", []string{"ast-source"}}, {"all kinds removed", allKinds}} {
			t.Run(order.name+"/"+tc.name, func(t *testing.T) {
				s := newSharedFixture(t, order.forkFirst)
				store := newPinStore(t)
				s.boot(t, store)
				upstream := s.lib(t, store, s.v2)
				wantLink(t, "first boot, upstream", upstream, s.v2)
				forkOld := s.lib(t, store, s.v1)
				wantLink(t, "first boot, fork", forkOld, s.v1)
				removeKinds(t, store, forkOld, tc.off...)

				s.clone(t, s.fork, true) // the fork catches up to v2
				ws := s.boot(t, store)
				shared := s.lib(t, store, s.v2)
				wantLink(t, "after the move", shared, s.v2)
				for _, k := range allKinds {
					if shared[k].name != upstream[k].name {
						t.Fatalf("fixture: fork and upstream %s names differ: %s, %s", k, shared[k].name, upstream[k].name)
					}
				}
				for _, k := range tc.off {
					if c, ok := store.components[nameOf(forkOld, k)]; !ok || c.Enabled {
						t.Errorf("after the move: the fork's old disabled %s %s was not left in place", k, nameOf(forkOld, k))
					}
				}
				wantRemoved(t, "after the move", ws, s.upstream, false)
				s.wantWarned(t, "after the move", shared, tc.off...)

				store.puts, store.dels = nil, nil
				s.boot(t, store)
				if len(store.puts)+len(store.dels) != 0 {
					t.Errorf("restart wrote puts=%v deletes=%v; want none", store.puts, store.dels)
				}
				wantLink(t, "after the restart", s.lib(t, store, s.v2), s.v2)

				// A runtime removal of the shared name stops both parents; Q1
				// keeps it off, and boot says so.
				removeKinds(t, store, shared, allKinds...)
				ws = s.boot(t, store)
				wantLink(t, "already disabled", s.lib(t, store, s.v2), s.v2, allKinds...)
				wantRemoved(t, "already disabled", ws, s.upstream, true)
				s.wantWarned(t, "already disabled", shared, allKinds...)
			})
		}
	}
}

// TestSubmoduleRemovalSharedNameEveryParentRemoved: when every parent that
// builds the shared name carries a removal to it, it is disabled and every
// old disabled envelope is deleted.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
func TestSubmoduleRemovalSharedNameEveryParentRemoved(t *testing.T) {
	for _, forkFirst := range []bool{false, true} {
		s := newSharedFixture(t, forkFirst)
		store := newPinStore(t)
		s.boot(t, store)
		removeKinds(t, store, s.lib(t, store, s.v2), "ast-source")
		removeKinds(t, store, s.lib(t, store, s.v1), "ast-source")
		oldUp, oldFork := s.lib(t, store, s.v2), s.lib(t, store, s.v1)

		// Both move to a third pin.
		subWrite(t, filepath.Join(s.sub, "v3.md"), "v3\n")
		subGit(t, s.sub, "add", ".")
		subGit(t, s.sub, "commit", "-q", "-m", "v3")
		v3 := subGit(t, s.sub, "rev-parse", "HEAD")
		subGit(t, filepath.Join(s.p, "lib"), "fetch", "-q", "origin")
		s.moveLib(t, v3)
		s.clone(t, s.upstream, true)
		s.clone(t, s.fork, true)
		ws := s.boot(t, store)
		wantLink(t, "after both moved", s.lib(t, store, v3), v3, "ast-source")
		for _, old := range []string{nameOf(oldUp, "ast-source"), nameOf(oldFork, "ast-source")} {
			if _, ok := store.components[old]; ok {
				t.Errorf("forkFirst=%v: the old disabled %s is still in the configuration", forkFirst, old)
			}
		}
		wantRemoved(t, "after both moved", ws, s.upstream, false)
	}
}

// TestSubmoduleRemovalSharedNameHeld: a fork whose removed lib is held by a
// plain clone leaves upstream's names enabled and unwarned; once the fork is
// initialized at upstream's pin, enabled wins with the warning.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalSharedNameHeld(t *testing.T) {
	for _, forkFirst := range []bool{false, true} {
		s := newSharedFixture(t, forkFirst)
		store := newPinStore(t)
		s.boot(t, store)
		upstream := s.lib(t, store, s.v2)
		forkOld := s.lib(t, store, s.v1)
		removeKinds(t, store, forkOld, allKinds...)

		s.clone(t, s.fork, false)
		ws := s.boot(t, store)
		wantLink(t, "held, upstream", s.lib(t, store, s.v2), s.v2)
		wantLink(t, "held, fork", s.lib(t, store, s.v1), s.v1, allKinds...)
		if !recordHolds(t, store, nameOf(forkOld, "ast-source")) {
			t.Errorf("forkFirst=%v: the fork's held names left the record", forkFirst)
		}
		if !ws[s.fork].Removed["lib"] {
			t.Errorf("forkFirst=%v: fork Removed = %v; want lib", forkFirst, ws[s.fork].Removed)
		}
		wantRemoved(t, "held", ws, s.upstream, false)
		if strings.Contains(s.log.String(), "shared by several parent sources") {
			t.Errorf("forkFirst=%v: a held fork warned:\n%s", forkFirst, s.log.String())
		}

		subGit(t, s.fork, "submodule", "update", "-q", "--init", "--recursive")
		ws = s.boot(t, store)
		wantLink(t, "after init", s.lib(t, store, s.v2), s.v2)
		wantRemoved(t, "after init", ws, s.upstream, false)
		s.wantWarned(t, "after init", upstream, allKinds...)
	}
}

// TestSubmoduleRemovalSharedNameHeldByOneBuiltByOther: a shared name the
// operator removed stays off while the fork holds it (plain clone) and
// upstream builds it; upstream's lib is off because of the shared removal,
// so boot warns naming both parents.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
func TestSubmoduleRemovalSharedNameHeldByOneBuiltByOther(t *testing.T) {
	s := newSharedFixture(t, false)
	s.moveLib(t, s.v1)
	s.clone(t, s.upstream, true) // both at v1: one set of names
	store := newPinStore(t)
	s.boot(t, store)
	shared := s.lib(t, store, s.v1)
	removeKinds(t, store, shared, allKinds...)

	s.clone(t, s.fork, false)
	s.boot(t, store)
	wantLink(t, "held by the fork", s.lib(t, store, s.v1), s.v1, allKinds...)
	s.wantWarned(t, "held by the fork", shared, allKinds...)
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

// wantRootedAt checks each named component is stored with its root at
// dir's lib.
func wantRootedAt(t *testing.T, step string, store *reconcileStore, ls linkState, dir string, kinds ...string) {
	t.Helper()
	for _, k := range kinds {
		name := nameOf(ls, k)
		roots, err := sourcespawn.ComponentRoots(name, store.components[name])
		if err != nil || len(roots) != 1 || roots[0] != filepath.Join(dir, "lib") {
			t.Errorf("%s: %s is rooted at %v; want %s", step, name, roots, filepath.Join(dir, "lib"))
		}
	}
}

// TestSubmoduleRemovalSharedNameSplit: a shared name the operator removed
// stays removed for the parent that keeps its pin when the other moves on,
// rooted at the parent that still builds it, across restarts; the moved
// parent's new pin is disabled; and when the second parent follows, or both
// move together, the removal reaches the new shared names and the old ones
// are deleted.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalSharedNameSplit(t *testing.T) {
	for _, forkFirst := range []bool{false, true} {
		for _, moveFork := range []bool{false, true} {
			for _, tc := range []struct {
				name string
				off  []string
			}{{"one kind", []string{"ast-source"}}, {"all kinds", allKinds}} {
				t.Run(fmt.Sprintf("forkFirst=%v/moveFork=%v/%s", forkFirst, moveFork, tc.name), func(t *testing.T) {
					s := newSharedFixture(t, forkFirst)
					s.clone(t, s.fork, true) // both at v2
					store := newPinStore(t)
					s.boot(t, store)
					shared := s.lib(t, store, s.v2)
					removeKinds(t, store, shared, tc.off...)
					s.boot(t, store)
					wantLink(t, "removed", s.lib(t, store, s.v2), s.v2, tc.off...)

					moved, stays := s.upstream, s.fork
					if moveFork {
						moved, stays = s.fork, s.upstream
					}
					v3 := s.addPin(t, "v3")
					s.moveLib(t, v3)
					s.clone(t, moved, true)
					ws := s.boot(t, store)
					kept := s.lib(t, store, s.v2)
					wantLink(t, "split", kept, s.v2, tc.off...)
					wantRootedAt(t, "split", store, kept, stays, tc.off...)
					wantLink(t, "split, moved", s.lib(t, store, v3), v3, tc.off...)
					if ws[stays].Removed["lib"] != (len(tc.off) == len(allKinds)) {
						t.Errorf("split: Removed of the parent that stayed = %v", ws[stays].Removed)
					}

					for restart := range 2 {
						store.puts, store.dels = nil, nil
						s.boot(t, store)
						if len(store.puts)+len(store.dels) != 0 {
							t.Errorf("restart %d after the split wrote puts=%v deletes=%v", restart+1, store.puts, store.dels)
						}
						wantLink(t, "restart after the split", s.lib(t, store, s.v2), s.v2, tc.off...)
						wantLink(t, "restart after the split, moved", s.lib(t, store, v3), v3, tc.off...)
					}

					s.clone(t, stays, true) // the other follows to v3
					s.boot(t, store)
					wantLink(t, "rejoined", s.lib(t, store, v3), v3, tc.off...)
					for _, k := range tc.off {
						if _, ok := store.components[nameOf(kept, k)]; ok {
							t.Errorf("rejoined: the v2 %s %s is still in the configuration", k, nameOf(kept, k))
						}
					}
				})
			}
		}
	}
	// Both move together from a removed shared name: each parent matches the
	// stored config by its own path, whichever parent's root it holds.
	for _, forkFirst := range []bool{false, true} {
		s := newSharedFixture(t, forkFirst)
		s.clone(t, s.fork, true)
		store := newPinStore(t)
		s.boot(t, store)
		shared := s.lib(t, store, s.v2)
		removeKinds(t, store, shared, allKinds...)
		v3 := s.addPin(t, "v3")
		s.moveLib(t, v3)
		s.clone(t, s.upstream, true)
		s.clone(t, s.fork, true)
		ws := s.boot(t, store)
		wantLink(t, fmt.Sprintf("forkFirst=%v: both moved", forkFirst), s.lib(t, store, v3), v3, allKinds...)
		for _, k := range allKinds {
			if _, ok := store.components[nameOf(shared, k)]; ok {
				t.Errorf("forkFirst=%v: both moved: the v2 %s is still in the configuration", forkFirst, k)
			}
		}
		wantRemoved(t, "both moved", ws, s.upstream, true)
	}
}

// TestSubmoduleRemovalSharedNameSplitWhileHeld: when the parent that keeps
// the old pin only holds it (plain clone), the other's move to a new pin
// does not delete it, and it is carried once that parent is initialized.
//
// spec: source-discovery / A submodule instance name several parents build stays enabled unless every parent removed it
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalSharedNameSplitWhileHeld(t *testing.T) {
	for _, forkFirst := range []bool{false, true} {
		s := newSharedFixture(t, forkFirst)
		s.clone(t, s.fork, true) // both at v2
		store := newPinStore(t)
		s.boot(t, store)
		shared := s.lib(t, store, s.v2)
		removeKinds(t, store, shared, allKinds...)

		s.clone(t, s.upstream, false) // upstream holds v2
		v3 := s.addPin(t, "v3")
		s.moveLib(t, v3)
		s.clone(t, s.fork, true)
		s.boot(t, store)
		step := fmt.Sprintf("forkFirst=%v: split while held", forkFirst)
		wantLink(t, step, s.lib(t, store, s.v2), s.v2, allKinds...)
		wantLink(t, step+", moved", s.lib(t, store, v3), v3, allKinds...)
		if !recordHolds(t, store, nameOf(shared, "ast-source")) {
			t.Errorf("%s: the held v2 names left the record", step)
		}

		subGit(t, s.upstream, "submodule", "update", "-q", "--init", "--recursive") // upstream's gitlink is v2
		s.boot(t, store)
		wantLink(t, step+", upstream initialized", s.lib(t, store, s.v2), s.v2, allKinds...)
	}
}
