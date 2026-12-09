package astsource

import (
	"path/filepath"
	"slices"
	"testing"
)

// TestLocalFallbackFollowsTheCallersEvidence is #641 (go-local-fallback-
// honours-replace D1): an import the caller's go.mod replaces, or any import
// under a go.work, gets no ID from a directory its path alone suggests unless
// the package is directly in the caller's module, and the answer is the same
// before another repository registers, while it is registered and after it
// stops, on a full pass and a watch parse.
//
// spec: code-call-graph / Go in-repo cross-package calls resolve to the defining entity
func TestLocalFallbackFollowsTheCallersEvidence(t *testing.T) {
	const (
		runMarker = "external:example.org/one/api.Run"
		newMarker = "external:example.org/one/api.New"
	)
	// lifecycle seeds the app over files and calls check with no peer, with a
	// separate checkout of example.org/one/api registered, and after it stops.
	// The checkout sits at the app's ../peer from the start, so a replace
	// naming it builds (review round 1, non-blocking).
	lifecycle := func(t *testing.T, files map[string]string, check func(t *testing.T, phase string, c *Component, pw *pathWatcher)) {
		t.Helper()
		reg := newPeerRegistry()
		parent := t.TempDir()
		root, peerRoot := filepath.Join(parent, "app"), filepath.Join(parent, "peer")
		writeFiles(t, root, files)
		writeFiles(t, peerRoot, map[string]string{"go.mod": "module example.org/one/api\n", "api.go": apiSrc})
		pw := newPeerPath(t, peerAuth, "app", root)
		c := newPeerComponent(t, reg, peerAuth, pw)
		seed(t, c, pw)
		check(t, "no peer registered", c, pw)

		peerPW := newPeerPath(t, peerAuth, "peer", peerRoot)
		peerC := newPeerComponent(t, reg, peerAuth, peerPW)
		seed(t, peerC, peerPW)
		check(t, "peer registered", c, pw)

		reg.close(peerC)
		check(t, "peer stopped", c, pw)
	}
	// withheld asserts the use file's calls carry the two markers and no ID
	// of app's api package at rel, nor of the peer.
	withheld := func(rel string) func(t *testing.T, phase string, c *Component, pw *pathWatcher) {
		return func(t *testing.T, phase string, c *Component, pw *pathWatcher) {
			t.Helper()
			full, watch := useCallsBoth(t, c, pw, "use/use.go")
			for how, got := range map[string]map[string][]string{"full pass": full, "watch parse": watch} {
				if !slices.Contains(got["F"], runMarker) || !slices.Contains(got["G"], newMarker) {
					t.Errorf("%s, %s: F calls %v, G calls %v; want %s and %s", phase, how, got["F"], got["G"], runMarker, newMarker)
				}
				for _, ids := range []map[string][]string{apiCalls("app", rel), apiCalls("peer", "api.go")} {
					for fn, list := range ids {
						for _, id := range list {
							if slices.Contains(got[fn], id) {
								t.Errorf("%s, %s: %s calls %s", phase, how, fn, id)
							}
						}
					}
				}
			}
		}
	}

	t.Run("replace_elsewhere_gives_no_decoy", func(t *testing.T) {
		// The reported layout: api/ is a nested module, declaring an unrelated
		// path or the import's own, and the caller replaces the import with a
		// sibling or an in-repository fork, which the go command builds.
		for name, tc := range map[string]struct{ replace, nested string }{
			"sibling":                    {"../peer", "example.org/tools"},
			"in_repo_fork":               {"./fork", "example.org/tools"},
			"sibling_matching_path":      {"../peer", "example.org/one/api"},
			"in_repo_fork_matching_path": {"./fork", "example.org/one/api"},
		} {
			t.Run(name, func(t *testing.T) {
				lifecycle(t, map[string]string{
					"go.mod":       "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => " + tc.replace + "\n",
					"api/go.mod":   "module " + tc.nested + "\n",
					"api/decoy.go": apiSrc,
					"fork/go.mod":  "module example.org/one/api\n", "fork/api.go": apiSrc,
					"use/use.go": useAPISrc("example.org/one/api"),
				}, withheld("api/decoy.go"))
			})
		}
	})

	t.Run("replace_with_its_own_directory_is_withheld", func(t *testing.T) {
		// The canonical layout: the go command does select api/, and the call
		// is withheld all the same (D1's cost, which the impact note admits).
		lifecycle(t, map[string]string{
			"go.mod":     "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ./api\n",
			"api/go.mod": "module example.org/one/api\n",
			"api/api.go": apiSrc,
			"use/use.go": useAPISrc("example.org/one/api"),
		}, withheld("api/api.go"))
	})

	t.Run("workspace_is_withheld", func(t *testing.T) {
		lifecycle(t, map[string]string{
			"go.mod":     "module example.org/one\n",
			"go.work":    "go 1.26\n\nuse (\n\t.\n\t./api\n)\n",
			"api/go.mod": "module example.org/one/api\n",
			"api/api.go": apiSrc,
			"use/use.go": useAPISrc("example.org/one/api"),
		}, withheld("api/api.go"))
	})

	t.Run("own_module_package_still_resolves", func(t *testing.T) {
		// Positive control (a guard on main): a package directly in
		// example.org/one, beside a covering replace and under a go.work.
		for name, gomod := range map[string]map[string]string{
			"replace":   {"go.mod": "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ../peer\n"},
			"workspace": {"go.mod": "module example.org/one\n", "go.work": "go 1.26\n\nuse .\n"},
		} {
			t.Run(name, func(t *testing.T) {
				files := map[string]string{
					"inner/api/api.go": apiSrc,
					"use/use.go":       useAPISrc("example.org/one/inner/api"),
				}
				for k, v := range gomod {
					files[k] = v
				}
				lifecycle(t, files, func(t *testing.T, phase string, c *Component, pw *pathWatcher) {
					t.Helper()
					full, watch := useCallsBoth(t, c, pw, "use/use.go")
					for how, got := range map[string]map[string][]string{"full pass": full, "watch parse": watch} {
						for fn, list := range apiCalls("app", "inner/api/api.go") {
							for _, id := range list {
								if !slices.Contains(got[fn], id) {
									t.Errorf("%s, %s: %s calls %v; want %s", phase, how, fn, got[fn], id)
								}
							}
						}
					}
				})
			})
		}
	})
}
