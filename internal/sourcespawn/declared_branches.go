package sourcespawn

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/workspace"
)

// declaredBranchRemedy is what an operator does about two git sources of one
// remote repository on different branches (#911).
const declaredBranchRemedy = "they share one checkout and can share one git component and one entity ID space, so only one " +
	"would be ingested; remove the redundant entry, or keep the default branch's entry with no branch and list only " +
	"the non-default branches in one repo source's branches " +
	"(moving to branch-scoped children can change those entities' IDs) (#911)"

// declaredGit is one declared git source of a remote repository: the git leaf
// it builds without a path, and how the operator wrote it.
type declaredGit struct {
	leaf  config.SourceEntry
	label string
}

// CheckDeclaredBranches refuses a declared source set in which two path-less
// git sources of one remote repository share one checkout or one git instance
// and declare different branches (#911). Such a pair shares the checkout
// <workspace_dir>/<URLToSlug(url)>, one git component, of which the later write
// silently replaces the other, and one entity ID space.
//
// It reads declarations only: a remote multi-branch source counts as its
// clone, a git source of its URL with no branch (a repo with branches cannot
// set branch), and a branch is compared as written, an unset one differing from
// a set one, so it never resolves a default branch or contacts a remote. It
// runs before ExpandRepoSources, which can list, fetch and update worktrees.
// Entries with a path have their own checkout and are left to the
// instance-takeover rule.
func CheckDeclaredBranches(sources []config.SourceEntry, opts Options) error {
	seen := map[string]declaredGit{}
	var msgs []string
	for _, src := range sources {
		d, ok := declaredRemoteGit(src)
		if !ok {
			continue
		}
		names, err := InstanceNames(d.leaf, opts)
		if err != nil {
			return err
		}
		// Two spellings of one repository (SSH and HTTPS, host case) build
		// different git instances but share the checkout, so the checkout
		// is a key too.
		keys := make([]string, 0, len(names)+1)
		for name := range names {
			keys = append(keys, name)
		}
		sort.Strings(keys)
		keys = append(keys, "checkout "+workspace.URLToSlug(d.leaf.URL))
		for _, key := range keys {
			prev, dup := seen[key]
			if !dup {
				seen[key] = d
				continue
			}
			if prev.leaf.Branch != d.leaf.Branch {
				msgs = append(msgs, fmt.Sprintf("%s and %s both use %s", prev.label, d.label, key))
				break // one report per pair
			}
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return &Error{
		Code:    CodeValidationFailed,
		Message: "two git sources of one remote repository declare different branches: " + strings.Join(msgs, "; ") + "; " + declaredBranchRemedy,
	}
}

// declaredRemoteGit returns the path-less git leaf src declares, if any.
func declaredRemoteGit(src config.SourceEntry) (declaredGit, bool) {
	if src.URL == "" {
		return declaredGit{}, false
	}
	switch {
	case src.Type == "repo" && len(src.Branches) > 0:
		clone := config.ParentCloneEntry(src)
		return declaredGit{leaf: clone, label: fmt.Sprintf("the clone of multi-branch repo source %s (%s)", src.URL, branchLabel(clone.Branch))}, true
	case (src.Type == "repo" || src.Type == "git") && src.Path == "":
		leaf := config.SourceEntry{Type: "git", URL: src.URL, Branch: src.Branch}
		return declaredGit{leaf: leaf, label: fmt.Sprintf("%s source %s (%s)", src.Type, src.URL, branchLabel(src.Branch))}, true
	}
	return declaredGit{}, false
}

func branchLabel(branch string) string {
	if branch == "" {
		return "no declared branch"
	}
	return fmt.Sprintf("branch %q", branch)
}

// cloneBranchTakeover refuses a runtime add whose request declares a branch
// and builds a git component under a name boot discovery owns for a remote
// multi-branch source's clone (#911). The clone declares no branch; its stored
// config may hold the resolved default, so the request's own branch, before
// resolution, is what is compared. A re-add over any other held entry stays an
// update of that entry.
func cloneBranchTakeover(existing semconfig.ComponentConfigs, pending []PlannedComponent, declaredBranch string, owned map[string]string) error {
	if declaredBranch == "" {
		return nil
	}
	var msgs []string
	for _, pc := range pending {
		if pc.Config.Name != "git-source" {
			continue
		}
		if _, ok := owned[pc.Instance]; !ok {
			continue
		}
		held, kept := existing[pc.Instance]
		if !kept || held.Name != "git-source" {
			continue
		}
		var cfg struct {
			RepoPath string `json:"repo_path"`
			RepoURL  string `json:"repo_url"`
		}
		if err := json.Unmarshal(held.Config, &cfg); err != nil {
			return &Error{Code: CodeValidationFailed, Message: "check entity-ID systems", Cause: err}
		}
		if cfg.RepoPath != "" || cfg.RepoURL == "" {
			continue // a branch worktree, not the clone
		}
		msgs = append(msgs, fmt.Sprintf("%s on branch %q would replace %s, the clone boot discovery owns for a multi-branch repo source of %s (no declared branch)",
			pc.Instance, declaredBranch, pc.Instance, cfg.RepoURL))
	}
	if len(msgs) == 0 {
		return nil
	}
	return &Error{Code: CodeValidationFailed, Message: strings.Join(msgs, "; ") + "; " + declaredBranchRemedy}
}
