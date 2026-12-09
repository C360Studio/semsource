package golang

import (
	"path/filepath"
	"slices"
	"testing"
)

// TestGoParser_RootClaimStandsOverTheDisk is #641 review round 1: under a
// go.work, a call or a field type into a package directly in the caller's root
// module resolves from the root claim an owning source supplied for the parse,
// an empty claim (a root go.mod the pass could not read) included; a parser
// given no claim reads the root go.mod itself.
//
// spec: code-call-graph / Go in-repo cross-package calls resolve to the defining entity
func TestGoParser_RootClaimStandsOverTheDisk(t *testing.T) {
	const (
		runID  = "acme.test-platform.app.golang.function.api-api-go-Run"
		doID   = "acme.test-platform.app.golang.method.api-api-go-C-Do"
		marker = "external:example.org/one/api.Run"
		typeID = "acme.test-platform.app.golang.struct.api-api-go-C"
		typeEx = "external:example.org/one/api.C"
	)
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":     "module example.org/one\n",
		"go.work":    "go 1.26\n\nuse .\n",
		"api/api.go": "package api\n\ntype C struct{}\n\nfunc (C) Do() {}\n\nfunc Run() {}\n",
		"use.go":     "package one\n\nimport \"example.org/one/api\"\n\ntype H struct{ c api.C }\n\nfunc Use(c api.C) { api.Run(); c.Do() }\n",
	})
	for _, tc := range []struct {
		name        string
		claim       *string // nil: no SetPeers
		want, avoid []string
	}{
		{"no claim reads the root go.mod", nil, []string{runID, doID, typeID}, nil},
		{"the claim matching the disk", ptr("example.org/one"), []string{runID, doID, typeID}, nil},
		{"an empty claim stays unknown", ptr(""), []string{marker, typeEx}, []string{runID, doID, typeID}},
		{"another claim is not this module", ptr("example.org/other"), []string{marker, typeEx}, []string{runID, doID, typeID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(testAuthority("acme"), "app", root)
			if tc.claim != nil {
				p.SetPeers(nil, *tc.claim)
			}
			ents := parseNamed(t, p, filepath.Join(root, "use.go"))
			calls := append(slices.Clone(ents["Use"].Calls), ents["H"].References...)
			for _, id := range tc.want {
				if !slices.Contains(calls, id) {
					t.Errorf("Use calls and H references %v, want %s", calls, id)
				}
			}
			for _, id := range tc.avoid {
				if slices.Contains(calls, id) {
					t.Errorf("Use calls or H references %s", id)
				}
			}
		})
	}
}

func ptr(s string) *string { return &s }
