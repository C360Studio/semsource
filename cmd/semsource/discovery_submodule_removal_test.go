package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/sourcespawn"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// subGit runs git in dir with file-protocol submodules allowed and returns
// its trimmed output.
func subGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func subWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func subRepo(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	subGit(t, dir, "init", "-q", "-b", "main")
	subWrite(t, filepath.Join(dir, "README.md"), "# "+name+"\n")
	subGit(t, dir, "add", ".")
	subGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// pinFixture is an upstream parent p linking submodule sub at "lib" and
// repository a at "a", where a links sub at "sub-b" (so the nested link is
// "a/sub-b"), and a clone of p that SemSource discovers. sub has two
// commits, v1 and v2; every link starts at v1.
type pinFixture struct {
	sub, a, p, clone string
	v1, v2           string
}

func newPinFixture(t *testing.T) *pinFixture {
	t.Helper()
	root := t.TempDir()
	f := &pinFixture{clone: filepath.Join(root, "clone")}
	f.sub = subRepo(t, root, "sub")
	f.v1 = subGit(t, f.sub, "rev-parse", "HEAD")
	subWrite(t, filepath.Join(f.sub, "v2.md"), "v2\n")
	subGit(t, f.sub, "add", ".")
	subGit(t, f.sub, "commit", "-q", "-m", "v2")
	f.v2 = subGit(t, f.sub, "rev-parse", "HEAD")

	f.a = subRepo(t, root, "a")
	subGit(t, f.a, "submodule", "add", "-q", f.sub, "sub-b")
	subGit(t, filepath.Join(f.a, "sub-b"), "checkout", "-q", f.v1)
	subGit(t, f.a, "add", ".")
	subGit(t, f.a, "commit", "-q", "-m", "link sub-b")

	f.p = subRepo(t, root, "p")
	subGit(t, f.p, "submodule", "add", "-q", f.sub, "lib")
	subGit(t, filepath.Join(f.p, "lib"), "checkout", "-q", f.v1)
	subGit(t, f.p, "submodule", "add", "-q", f.a, "a")
	subGit(t, f.p, "add", ".")
	subGit(t, f.p, "commit", "-q", "-m", "link lib and a")
	f.reclone(t, true)
	return f
}

// reclone replaces the clone with a fresh clone of p at the same path,
// recursive or plain (gitlinks kept, submodule trees empty).
func (f *pinFixture) reclone(t *testing.T, recursive bool) {
	t.Helper()
	if err := os.RemoveAll(f.clone); err != nil {
		t.Fatal(err)
	}
	args := []string{"clone", "-q"}
	if recursive {
		args = append(args, "--recurse-submodules")
	}
	subGit(t, filepath.Dir(f.clone), append(args, f.p, f.clone)...)
}

// moveLib moves p's "lib" pin to sha.
func (f *pinFixture) moveLib(t *testing.T, sha string) {
	t.Helper()
	subGit(t, filepath.Join(f.p, "lib"), "checkout", "-q", sha)
	subGit(t, f.p, "add", "lib")
	subGit(t, f.p, "commit", "-q", "-m", "move lib")
}

// moveNested moves a's "sub-b" pin to sha and bumps p's "a" pin to that
// commit of a.
func (f *pinFixture) moveNested(t *testing.T, sha string) {
	t.Helper()
	subGit(t, filepath.Join(f.a, "sub-b"), "checkout", "-q", sha)
	subGit(t, f.a, "add", "sub-b")
	subGit(t, f.a, "commit", "-q", "-m", "move sub-b")
	inP := filepath.Join(f.p, "a")
	subGit(t, inP, "fetch", "-q", "origin")
	subGit(t, inP, "checkout", "-q", subGit(t, f.a, "rev-parse", "HEAD"))
	subGit(t, f.p, "add", "a")
	subGit(t, f.p, "commit", "-q", "-m", "bump a")
}

func newPinStore(t *testing.T) *reconcileStore {
	return &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
}

// boot runs boot-time discovery for one repo source over the clone and
// returns its submodule watch.
func (f *pinFixture) boot(t *testing.T, store *reconcileStore) sourcemanifest.DiscoveryWatch {
	t.Helper()
	cfg := &config.Config{Namespace: "acme"}
	expand := &config.ExpandResult{Declared: []config.SourceEntry{{Type: "repo", Path: f.clone, Languages: []string{"go"}}}}
	watches, err := admitDiscovered(context.Background(), cfg, expand, semconfig.ComponentConfigs{}, store,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if len(watches) != 1 || watches[0].Kind != "submodule" {
		t.Fatalf("watches = %+v; want one submodule watch", watches)
	}
	return watches[0]
}

// linkState is one link's components in the store: factory to the name and
// whether it is enabled, found by the link's checkout path.
type linkState map[string]linkComponent

type linkComponent struct {
	name    string
	enabled bool
	config  string
}

func (f *pinFixture) link(t *testing.T, store *reconcileStore, rel string) linkState {
	t.Helper()
	root := filepath.Join(f.clone, filepath.FromSlash(rel))
	out := linkState{}
	for name, cc := range store.components {
		roots, err := sourcespawn.ComponentRoots(name, cc)
		if err != nil || len(roots) != 1 || roots[0] != root {
			continue
		}
		if prev, dup := out[cc.Name]; dup {
			t.Fatalf("%s: two %s components, %s and %s", rel, cc.Name, prev.name, name)
		}
		out[cc.Name] = linkComponent{name, cc.Enabled, string(cc.Config)}
	}
	return out
}

// remove disables the named kinds of one link as a runtime removal does.
func (f *pinFixture) remove(t *testing.T, store *reconcileStore, rel string, kinds ...string) {
	t.Helper()
	ls := f.link(t, store, rel)
	for _, k := range kinds {
		c, ok := ls[k]
		if !ok {
			t.Fatalf("%s has no %s component to remove: %+v", rel, k, ls)
		}
		if err := sourcespawn.Remove(context.Background(), c.name, store); err != nil {
			t.Fatal(err)
		}
	}
}

// wantLink checks a link holds one component per kind, each configured for
// the pin (ast's version, docs' and config's project carry the 12-hex SHA),
// enabled exactly when not listed in off.
func wantLink(t *testing.T, step string, ls linkState, sha string, off ...string) {
	t.Helper()
	if len(ls) != len(submoduleKinds) {
		t.Fatalf("%s: components %+v; want one per kind %v", step, ls, submoduleKinds)
	}
	for _, k := range submoduleKinds {
		c := ls[k]
		if !strings.Contains(c.config, `"`+sha[:12]+`"`) && !strings.Contains(c.config, "-"+sha[:12]+`"`) {
			t.Errorf("%s: %s %s is not configured for the pin %s: %s", step, k, c.name, sha[:12], c.config)
		}
		disabled := false
		for _, o := range off {
			disabled = disabled || o == k
		}
		if c.enabled == disabled {
			t.Errorf("%s: %s %s enabled=%v; want %v", step, k, c.name, c.enabled, !disabled)
		}
	}
}

func recordHolds(t *testing.T, store *reconcileStore, names ...string) bool {
	t.Helper()
	recorded := map[string]bool{}
	for _, r := range recordOf(t, store) {
		for _, n := range r.Components {
			recorded[n] = true
		}
	}
	for _, n := range names {
		if !recorded[n] {
			return false
		}
	}
	return true
}

func nameOf(ls linkState, kind string) string { return ls[kind].name }

var allKinds = []string{"ast-source", "doc-source", "cfgfile-source"}

// TestSubmoduleRemovalFollowsMovedPin: a runtime removal of a submodule's
// components is carried, kind by kind, to the components a moved pin builds,
// and the old disabled envelopes are deleted in the same boot; a link with
// nothing removed is replaced enabled as before.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalFollowsMovedPin(t *testing.T) {
	for _, tc := range []struct {
		name string
		off  []string
	}{
		{"one kind removed", []string{"ast-source"}},
		{"all kinds removed", allKinds},
		{"nothing removed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPinFixture(t)
			store := newPinStore(t)
			f.boot(t, store)
			wantLink(t, "first boot", f.link(t, store, "lib"), f.v1)
			if len(tc.off) > 0 {
				f.remove(t, store, "lib", tc.off...)
			}
			before := f.link(t, store, "lib")

			f.moveLib(t, f.v2)
			f.reclone(t, true)
			w := f.boot(t, store)
			after := f.link(t, store, "lib")
			wantLink(t, "after the move", after, f.v2, tc.off...)
			for _, k := range allKinds {
				if _, ok := store.components[nameOf(before, k)]; ok {
					t.Errorf("the %s component of the old pin %s is still in the configuration", k, nameOf(before, k))
				}
			}
			if w.Removed["lib"] != (len(tc.off) == len(allKinds)) {
				t.Errorf("Removed = %v; want lib fully removed only when every kind is off", w.Removed)
			}
			// The nested link and its parent link were untouched.
			wantLink(t, "a", f.link(t, store, "a"), subGit(t, f.a, "rev-parse", "HEAD"))
			wantLink(t, "a/sub-b", f.link(t, store, "a/sub-b"), f.v1)

			store.puts, store.dels = nil, nil
			f.boot(t, store)
			if len(store.puts)+len(store.dels) != 0 {
				t.Errorf("a second boot wrote puts=%v deletes=%v; want none", store.puts, store.dels)
			}
		})
	}
}

// TestSubmoduleRemovalInterruptedCarry: a boot that stopped after putting the
// carried component and before deleting the old one (the pending record
// names both) finishes the delete at the next boot.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalInterruptedCarry(t *testing.T) {
	f := newPinFixture(t)
	store := newPinStore(t)
	f.boot(t, store)
	f.remove(t, store, "lib", "ast-source")
	old := f.link(t, store, "lib")
	oldAST := store.components[nameOf(old, "ast-source")]

	f.moveLib(t, f.v2)
	f.reclone(t, true)
	f.boot(t, store)
	// Undo the delete and put the old name back in the record, as a boot
	// stopped between the put and the delete leaves it.
	store.components[nameOf(old, "ast-source")] = oldAST
	m := manifestOf(t, store)
	for i := range m.Discovered {
		m.Discovered[i].Components = append(m.Discovered[i].Components, nameOf(old, "ast-source"))
	}
	store.components["source-manifest"] = manifestWith(t, nil, m.Discovered)

	f.boot(t, store)
	if _, ok := store.components[nameOf(old, "ast-source")]; ok {
		t.Error("the old pin's disabled ast component survived the next boot")
	}
	wantLink(t, "after the retry", f.link(t, store, "lib"), f.v2, "ast-source")
}

// TestSubmoduleRemovalHeldWhileUnpopulated: between a plain clone and
// submodule init the gitlink exists without a tree; the recorded disabled
// components stay recorded and in place, an enabled one retires, the runtime
// check is told which paths are fully removed, and once the tree is populated
// the usual carry applies.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestSubmoduleRemovalHeldWhileUnpopulated(t *testing.T) {
	for _, tc := range []struct {
		name string
		off  []string
	}{
		{"all kinds removed", allKinds},
		{"only ast removed", []string{"ast-source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPinFixture(t)
			store := newPinStore(t)
			f.boot(t, store)
			f.remove(t, store, "lib", tc.off...)
			old := f.link(t, store, "lib")

			f.moveLib(t, f.v2)
			f.reclone(t, false)
			w := f.boot(t, store)
			held := f.link(t, store, "lib")
			for _, k := range allKinds {
				removed := len(tc.off) == len(allKinds) || k == "ast-source"
				c, present := held[k]
				switch {
				case removed && (!present || c.enabled || c.name != nameOf(old, k)):
					t.Errorf("unpopulated boot: %s = %+v; want %s kept disabled", k, c, nameOf(old, k))
				case removed && !recordHolds(t, store, c.name):
					t.Errorf("unpopulated boot: %s dropped from the record", c.name)
				case !removed && present:
					t.Errorf("unpopulated boot: enabled %s %s kept; want it retired", k, c.name)
				}
			}
			if w.Removed["lib"] != (len(tc.off) == len(allKinds)) {
				t.Errorf("unpopulated boot: Removed = %v; want lib only when every kind is off", w.Removed)
			}

			subGit(t, f.clone, "submodule", "update", "-q", "--init", "--recursive")
			f.boot(t, store)
			wantLink(t, "after init", f.link(t, store, "lib"), f.v2, tc.off...)
			for _, k := range tc.off {
				if _, ok := store.components[nameOf(old, k)]; ok {
					t.Errorf("after init: the old pin's %s %s is still in the configuration", k, nameOf(old, k))
				}
			}
		})
	}
}

// TestSubmoduleRemovalHeldBeneathEmptyAncestor: a nested link the empty tree
// of its ancestor hides after a plain clone keeps its removals through the
// plain-clone boot and a non-recursive init (now listed but empty at its own
// path), and the carry applies once it is populated; each path is judged on
// its own for the runtime check.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestSubmoduleRemovalHeldBeneathEmptyAncestor(t *testing.T) {
	for _, tc := range []struct {
		name string
		off  []string
	}{
		{"all kinds removed", allKinds},
		{"only ast removed", []string{"ast-source"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPinFixture(t)
			store := newPinStore(t)
			f.boot(t, store)
			f.remove(t, store, "a/sub-b", tc.off...)
			old := f.link(t, store, "a/sub-b")
			full := len(tc.off) == len(allKinds)

			f.moveNested(t, f.v2)
			f.reclone(t, false)
			for _, step := range []string{"plain clone", "non-recursive init"} {
				if step == "non-recursive init" {
					subGit(t, f.clone, "submodule", "update", "-q", "--init")
				}
				w := f.boot(t, store)
				held := f.link(t, store, "a/sub-b")
				for _, k := range tc.off {
					if c := held[k]; c.enabled || c.name != nameOf(old, k) || !recordHolds(t, store, c.name) {
						t.Errorf("%s: %s = %+v; want %s kept disabled and recorded", step, k, c, nameOf(old, k))
					}
				}
				if w.Removed["a/sub-b"] != full || w.Removed["a"] {
					t.Errorf("%s: Removed = %v; want a/sub-b only when every kind is off, never a", step, w.Removed)
				}
			}

			subGit(t, f.clone, "submodule", "update", "-q", "--init", "--recursive")
			w := f.boot(t, store)
			wantLink(t, "after recursive init", f.link(t, store, "a/sub-b"), f.v2, tc.off...)
			wantLink(t, "a after recursive init", f.link(t, store, "a"), subGit(t, f.a, "rev-parse", "HEAD"))
			for _, k := range tc.off {
				if _, ok := store.components[nameOf(old, k)]; ok {
					t.Errorf("the old nested pin's %s %s is still in the configuration", k, nameOf(old, k))
				}
			}
			if w.Removed["a/sub-b"] != full {
				t.Errorf("after recursive init: Removed = %v", w.Removed)
			}
		})
	}
}

// TestSubmoduleRemovalHoldComparesWholeSegments: a disabled component of a
// link "ab" whose gitlink is gone is not held by an empty link "a" beside it,
// though "a" is a string prefix of "ab".
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestSubmoduleRemovalHoldComparesWholeSegments(t *testing.T) {
	f := newPinFixture(t)
	subGit(t, f.p, "submodule", "add", "-q", f.sub, "ab")
	subGit(t, f.p, "commit", "-q", "-m", "link ab")
	f.reclone(t, true)
	store := newPinStore(t)
	f.boot(t, store)
	f.remove(t, store, "ab", allKinds...)
	ab := f.link(t, store, "ab")

	subGit(t, f.p, "rm", "-q", "ab")
	subGit(t, f.p, "commit", "-q", "-m", "drop ab")
	f.reclone(t, false) // "a" is now an empty gitlink
	f.boot(t, store)
	for _, k := range allKinds {
		if recordHolds(t, store, nameOf(ab, k)) {
			t.Errorf("%s of the gone link ab is still recorded; an empty a must not hold it", nameOf(ab, k))
		}
	}
}

// TestBeneathAny pins the segment rule over literals.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
func TestBeneathAny(t *testing.T) {
	dirs := []string{filepath.FromSlash("/c/a")}
	for _, tc := range []struct {
		roots []string
		want  bool
	}{
		{[]string{"/c/a"}, true},
		{[]string{"/c/a/sub-b"}, true},
		{[]string{"/c/a/x/y"}, true},
		{[]string{"/c/ab"}, false},
		{[]string{"/c/ab/sub"}, false},
		{[]string{"/c"}, false},
		{[]string{"/c/a/sub-b", "/c/ab"}, false},
		{nil, false},
	} {
		roots := make([]string, len(tc.roots))
		for i, r := range tc.roots {
			roots[i] = filepath.FromSlash(r)
		}
		if got := beneathAny(roots, dirs); got != tc.want {
			t.Errorf("beneathAny(%v) = %v; want %v", tc.roots, got, tc.want)
		}
	}
}

// TestSubmoduleRemovalFailedParentCarriesNothing: a submodule parent whose
// checkout is missing at boot (awaiting checkout) keeps its recorded names,
// the disabled ones included, and deletes nothing.
//
// spec: source-discovery / A runtime removal of a submodule follows its link across pin moves
// spec: source-discovery / Discovery failures are typed status and never fail boot
func TestSubmoduleRemovalFailedParentCarriesNothing(t *testing.T) {
	f := newPinFixture(t)
	store := newPinStore(t)
	f.boot(t, store)
	f.remove(t, store, "lib", "ast-source")
	ast := nameOf(f.link(t, store, "lib"), "ast-source")

	if err := os.RemoveAll(f.clone); err != nil {
		t.Fatal(err)
	}
	store.dels = nil
	w := f.boot(t, store)
	if w.State != config.DiscoveryAwaitingCheckout {
		t.Fatalf("state = %s; want awaiting_checkout", w.State)
	}
	if len(store.dels) != 0 {
		t.Errorf("a parent awaiting its checkout deleted %v; want nothing", store.dels)
	}
	if c, ok := store.components[ast]; !ok || c.Enabled || !recordHolds(t, store, ast) {
		t.Errorf("the disabled ast %s was not kept disabled and recorded", ast)
	}
	if len(w.Removed) != 0 {
		t.Errorf("Removed = %v; want none for a parent that was not listed", w.Removed)
	}
}
