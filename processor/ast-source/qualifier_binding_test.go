package astsource

import (
	"path/filepath"
	"slices"
	"testing"

	semsourceast "github.com/c360studio/semsource/source/ast"
)

// TestFunctionQualifierBindsTheDeclaredNameAcrossPeers is #642 through the
// component: the caller module example.org/app imports example.org/driver/v2,
// which a separate checkout declares as package sdk, and its own
// example.org/app/sdk, whose decoy.go declares package localname. Before the
// driver's checkout registers, while it is registered and after it stops, on a
// full pass and a watch parse, no call targets an ID or marker of app/sdk.
// Without a replace the registered driver is eligible and its IDs are the
// answer (the positive control); under a covering replace or a go.work it is
// withheld, and the calls keep their spelled form.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestFunctionQualifierBindsTheDeclaredNameAcrossPeers(t *testing.T) {
	drv := "package sdk\n\ntype C struct{}\n\nfunc (c *C) Do() {}\n\nfunc New() *C { return nil }\n\nfunc Run() {}\n"
	decoy := "package localname\n\ntype C struct{}\n\nfunc (c *C) Do() {}\n\nfunc New() *C { return nil }\n\nfunc Run() {}\n"
	use := "package use\n\nimport (\n\t\"example.org/app/sdk\"\n\t\"example.org/driver/v2\"\n)\n\nvar _ = localname.Run\n\n" +
		"func F() {\n\tsdk.Run()\n}\n\nfunc G() {\n\tx := sdk.New()\n\tx.Do()\n}\n\nfunc H(c *sdk.C) {\n\tc.Do()\n}\n"
	wrong := apiCalls("app", "sdk/decoy.go")
	wrong["F"] = append(wrong["F"], "external:example.org/app/sdk.Run")
	wrong["G"] = append(wrong["G"], "external:example.org/app/sdk.New")
	unresolved := map[string][]string{"F": {"sdk.Run"}, "G": {"sdk.New"}}
	for name, tc := range map[string]struct {
		files    map[string]string
		eligible bool // the registered driver serves the import
	}{
		"no_replace": {files: map[string]string{"go.mod": "module example.org/app\n\nrequire example.org/driver/v2 v2.0.0\n"}, eligible: true},
		"replace":    {files: map[string]string{"go.mod": "module example.org/app\n\nrequire example.org/driver/v2 v2.0.0\n\nreplace example.org/driver/v2 => ../driver\n"}},
		"workspace":  {files: map[string]string{"go.mod": "module example.org/app\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t../driver\n)\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			reg := newPeerRegistry()
			parent := t.TempDir()
			root, drvRoot := filepath.Join(parent, "app"), filepath.Join(parent, "driver")
			files := map[string]string{"sdk/decoy.go": decoy, "use/use.go": use}
			for k, v := range tc.files {
				files[k] = v
			}
			writeFiles(t, root, files)
			writeFiles(t, drvRoot, map[string]string{"go.mod": "module example.org/driver/v2\n", "sdk.go": drv})
			pw := newPeerPath(t, peerAuth, "app", root)
			c := newPeerComponent(t, reg, peerAuth, pw)
			seed(t, c, pw)

			check := func(phase string, want map[string][]string) {
				t.Helper()
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				for how, got := range map[string]map[string][]string{"full pass": full, "watch parse": watch} {
					for fn, ids := range wrong {
						for _, id := range ids {
							if slices.Contains(got[fn], id) {
								t.Errorf("%s, %s: %s calls %s", phase, how, fn, id)
							}
						}
					}
					for fn, ids := range want {
						for _, id := range ids {
							if !slices.Contains(got[fn], id) {
								t.Errorf("%s, %s: %s calls %v, want %s", phase, how, fn, got[fn], id)
							}
						}
					}
				}
			}
			check("no peer registered", unresolved)

			dpw := newPeerPath(t, peerAuth, "driver", drvRoot)
			dc := newPeerComponent(t, reg, peerAuth, dpw)
			seed(t, dc, dpw)
			if tc.eligible {
				check("driver registered", apiCalls("driver", "sdk.go"))
			} else {
				check("driver registered and withheld", unresolved)
			}

			reg.close(dc)
			check("driver stopped", unresolved)
		})
	}
}

// TestFunctionQualifierEvidenceFollowsOwnership is #642 review round 1
// (record 7539210941, finding 2): only a directory of the caller's own module
// or a peer eligible for the import is evidence of a declared name, so a
// checkout Go does not select never changes base's answer. Before a separate
// checkout registers, while it is registered and after it stops, on a full
// pass and a watch parse:
//   - a caller importing its own example.org/app/q (plainly or aliased q) and
//     example.org/driver, which a replace or go.work selects as package
//     actualdriver, keeps q.G() at q/q.go's G while a checkout of the driver
//     declaring package q is registered;
//   - a caller importing example.org/app/sub, which a replace or go.work
//     selects outside the tree as package sub, keeps base's marker while a
//     nested module at sub/ declares package decoy.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestFunctionQualifierEvidenceFollowsOwnership(t *testing.T) {
	const (
		localG    = "acme.test.app.golang.function.q-q-go-G"
		subMarker = "external:example.org/app/sub.F"
	)
	stubs := "\n\nfunc G() {}\n\nfunc H() {}\n"
	type layout struct {
		app, selected, peer map[string]string
		want                string
	}
	cases := map[string]layout{}
	for _, imp := range []string{"plain", "aliased"} {
		alias := ""
		if imp == "aliased" {
			alias = "q "
		}
		use := "package use\n\nimport (\n\t" + alias + "\"example.org/app/q\"\n\t\"example.org/driver\"\n)\n\n" +
			"var _ = actualdriver.X\n\nfunc F() {\n\tq.G()\n}" + stubs
		selected := map[string]string{"go.mod": "module example.org/driver\n", "d.go": "package actualdriver\n\nvar X int\n"}
		peer := map[string]string{"go.mod": "module example.org/driver\n", "d.go": "package q\n\nfunc G() {}\n"}
		cases["local_"+imp+"_replace"] = layout{app: map[string]string{
			"go.mod": "module example.org/app\n\nrequire example.org/driver v1.0.0\n\nreplace example.org/driver => ../selected\n",
			"q/q.go": "package q\n\nfunc G() {}\n", "use/use.go": use,
		}, selected: selected, peer: peer, want: localG}
		cases["local_"+imp+"_workspace"] = layout{app: map[string]string{
			"go.mod": "module example.org/app\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t../selected\n)\n",
			"q/q.go": "package q\n\nfunc G() {}\n", "use/use.go": use,
		}, selected: selected, peer: peer, want: localG}
	}
	subUse := "package use\n\nimport \"example.org/app/sub\"\n\nfunc F() {\n\tsub.F()\n}" + stubs
	sub := map[string]string{"go.mod": "module example.org/app/sub\n", "s.go": "package sub\n\nfunc F() {}\n"}
	cases["nested_decoy_replace"] = layout{app: map[string]string{
		"go.mod":     "module example.org/app\n\nrequire example.org/app/sub v0.0.0\n\nreplace example.org/app/sub => ../selected\n",
		"sub/go.mod": "module example.org/decoy\n", "sub/decoy.go": "package decoy\n\nfunc F() {}\n", "use/use.go": subUse,
	}, selected: sub, peer: sub, want: subMarker}
	cases["nested_decoy_workspace"] = layout{app: map[string]string{
		"go.mod": "module example.org/app\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t../selected\n)\n",
		"sub/go.mod": "module example.org/decoy\n", "sub/decoy.go": "package decoy\n\nfunc F() {}\n", "use/use.go": subUse,
	}, selected: sub, peer: sub, want: subMarker}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			reg := newPeerRegistry()
			parent := t.TempDir()
			root := filepath.Join(parent, "app")
			writeFiles(t, root, tc.app)
			writeFiles(t, filepath.Join(parent, "selected"), tc.selected)
			writeFiles(t, filepath.Join(parent, "peer"), tc.peer)
			pw := newPeerPath(t, peerAuth, "app", root)
			c := newPeerComponent(t, reg, peerAuth, pw)
			seed(t, c, pw)
			check := func(phase string) {
				t.Helper()
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				for how, got := range map[string][]string{"full pass": full["F"], "watch parse": watch["F"]} {
					if !slices.Contains(got, tc.want) {
						t.Errorf("%s, %s: F calls %v, want %s", phase, how, got, tc.want)
					}
				}
			}
			check("no peer registered")
			ppw := newPeerPath(t, peerAuth, "peer", filepath.Join(parent, "peer"))
			pc := newPeerComponent(t, reg, peerAuth, ppw)
			seed(t, pc, ppw)
			check("unselected checkout registered")
			reg.close(pc)
			check("unselected checkout stopped")
		})
	}
}

// TestSamePathExceptionNeedsTheBoundPackage is #642 review round 2 (record
// 7539571911) through the component, on a full pass and a watch parse: an alias
// binds q, and a later blank or dot import of the same decoded path is base's
// pick, whose literal names an unrelated directory (an unrelated nested module
// at q/ while example.org/app/q is required, or a directory literally named
// \x61 beside testdata/a/q). Neither decoy's F is a target; each caller keeps
// the spelled q.F.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestSamePathExceptionNeedsTheBoundPackage(t *testing.T) {
	stubs := "\n\nfunc G() {}\n\nfunc H() {}\n"
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":                    "module example.org/app\n\nrequire example.org/app/q v1.0.0\n",
		"q/go.mod":                  "module example.org/different\n",
		"q/decoy.go":                "package q\n\nfunc F() int { return 2 }\n",
		"testdata/a/q/selected.go":  "package q\n\nfunc F() int { return 1 }\n\nfunc Sel() {}\n",
		"testdata/\\x61/q/decoy.go": "package q\n\nfunc F() int { return 2 }\n",
		"nb/use.go":                 "package nb\n\nimport (\n\tq \"example.org/app/q\"\n\t_ \"example.org/app/q\"\n)\n\nfunc F() {\n\tq.F()\n}" + stubs,
		"nd/use.go":                 "package nd\n\nimport (\n\tq \"example.org/app/q\"\n\t. \"example.org/app/q\"\n)\n\nfunc F() {\n\tq.F()\n\tSel()\n}" + stubs,
		"eb/use.go":                 "package eb\n\nimport (\n\tq \"example.org/app/testdata/a/q\"\n\t_ \"example.org/app/testdata/\\x61/q\"\n)\n\nfunc F() {\n\tq.F()\n}" + stubs,
		"ed/use.go":                 "package ed\n\nimport (\n\tq \"example.org/app/testdata/a/q\"\n\t. \"example.org/app/testdata/\\x61/q\"\n)\n\nfunc F() {\n\tq.F()\n\tSel()\n}" + stubs,
	})
	reg := newPeerRegistry()
	pw := newPeerPath(t, peerAuth, "app", root)
	c := newPeerComponent(t, reg, peerAuth, pw)
	seed(t, c, pw)
	var decoys []string
	for _, rel := range []string{"q/decoy.go", "testdata/\\x61/q/decoy.go"} {
		decoys = append(decoys, semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "F", rel).ID)
	}
	for _, rel := range []string{"nb/use.go", "nd/use.go", "eb/use.go", "ed/use.go"} {
		full, watch := useCallsBoth(t, c, pw, rel)
		for how, got := range map[string][]string{"full pass": full["F"], "watch parse": watch["F"]} {
			for _, id := range decoys {
				if slices.Contains(got, id) {
					t.Errorf("%s, %s: F calls the decoy %s", rel, how, id)
				}
			}
			if !slices.Contains(got, "q.F") {
				t.Errorf("%s, %s: F calls %v, want the unresolved q.F", rel, how, got)
			}
		}
	}
}
