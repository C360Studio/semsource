package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// A host that cannot resolve (.invalid, RFC 2606): no verdict below needs it.
const branchPairURL = "https://git.example.invalid/acme/app"

// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestValidateRefusesTwoBranchesOfOneRemote(t *testing.T) {
	cases := []struct {
		name    string
		sources []config.SourceEntry
		refused []string
	}{
		{
			name: "two repo sources on main and feature/b",
			sources: []config.SourceEntry{
				{Type: "repo", URL: branchPairURL, Branch: "main"},
				{Type: "repo", URL: branchPairURL, Branch: "feature/b"},
			},
			refused: []string{`(branch "main")`, `(branch "feature/b")`},
		},
		{
			name: "a git source on feature/b beside a multi-branch source",
			sources: []config.SourceEntry{
				{Type: "repo", URL: branchPairURL, Branches: []string{"main", "feature/*"}},
				{Type: "git", URL: branchPairURL, Branch: "feature/b"},
			},
			refused: []string{"the clone of multi-branch repo source " + branchPairURL + " (no declared branch)", `git source ` + branchPairURL + ` (branch "feature/b")`},
		},
		{
			name: "one branch listed twice",
			sources: []config.SourceEntry{
				{Type: "repo", URL: branchPairURL, Branch: "main"},
				{Type: "repo", URL: branchPairURL, Branch: "main"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "semsource.json")
			writeSourcesConfig(t, path, tc.sources)
			term, _ := newTestTerm("")
			err := Validate(context.Background(), term, path)
			if tc.refused == nil {
				if err != nil {
					t.Fatalf("valid config refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("config with two branches of one remote validated")
			}
			for _, want := range tc.refused {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestAddRefusesASecondBranchOfOneRemoteWithoutWriting(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "semsource.json")
	writeSourcesConfig(t, cfgPath, []config.SourceEntry{{Type: "repo", URL: branchPairURL}})
	before := readFile(t, cfgPath)
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	revision := cfg.ConfigRevision

	term, _ := newTestTerm("")
	err = Add(term, cfgPath, []string{"git", "--url", branchPairURL, "--branch", "feature/b"})
	if err == nil {
		t.Fatal("semsource add admitted a git source on feature/b beside a repo source of the same URL")
	}
	for _, want := range []string{`repo source ` + branchPairURL + ` (no declared branch)`, `git source ` + branchPairURL + ` (branch "feature/b")`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if after := readFile(t, cfgPath); after != before {
		t.Errorf("the config file changed despite the refusal:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	after, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.ConfigRevision != revision {
		t.Errorf("config_revision after a refused add = %d, want %d", after.ConfigRevision, revision)
	}

	// The same add on another repository is written.
	if err := Add(term, cfgPath, []string{"git", "--url", "https://git.example.invalid/acme/other", "--branch", "feature/b"}); err != nil {
		t.Fatalf("unrelated add refused: %v", err)
	}
}
