package astsource

import (
	"path/filepath"
	"slices"
	"testing"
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
