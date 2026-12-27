package workspace

import (
	"context"
	"log/slog"
	"os/exec"
	"sync"
	"time"
)

// BranchState describes a discovered branch and its worktree.
type BranchState struct {
	Branch       string // full branch name, e.g. "scenario/auth-flow"
	Slug         string // filesystem-safe slug, e.g. "scenario-auth-flow"
	WorktreePath string // absolute path to worktree directory
}

// BranchWatcher periodically discovers branches matching glob patterns
// and ensures each has a worktree. It reports added and removed branches
// as deltas on each Discover call.
type BranchWatcher struct {
	repoPath     string
	patterns     []string
	worktreeBase string
	maxBranches  int
	remote       *Options
	logger       *slog.Logger

	mu    sync.Mutex
	known map[string]BranchState // branch name → state
	// refreshFailed are admitted branches the last DiscoverFrom could not
	// fast-forward to the remote tip; they stay admitted at their commit.
	refreshFailed []string
}

// BranchWatcherConfig configures a BranchWatcher.
type BranchWatcherConfig struct {
	RepoPath     string   // path to the git repository
	Patterns     []string // branch name glob patterns
	WorktreeBase string   // base directory for managed worktrees
	MaxBranches  int      // safety cap (0 = default 50)
	// Remote is set for a remote source's checkout: each admitted branch
	// with no local branch is fetched from origin first (EnsureRemoteBranch),
	// each one that already had a local branch is fast-forwarded to the
	// remote tip (RefreshBranch), and a worktree only supplies the path of a
	// listed branch.
	Remote *Options
	Logger *slog.Logger
}

// DefaultMaxBranches is the branch cap when a source sets none.
const DefaultMaxBranches = 50

// NewBranchWatcher creates a new BranchWatcher.
func NewBranchWatcher(cfg BranchWatcherConfig) *BranchWatcher {
	limit := cfg.MaxBranches
	if limit <= 0 {
		limit = DefaultMaxBranches
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &BranchWatcher{
		repoPath:     cfg.RepoPath,
		patterns:     cfg.Patterns,
		worktreeBase: cfg.WorktreeBase,
		maxBranches:  limit,
		remote:       cfg.Remote,
		logger:       logger,
		known:        make(map[string]BranchState),
	}
}

// Discover checks for local branches matching the configured patterns and
// ensures each has a worktree. Returns branches that were added or removed
// since the last call.
func (bw *BranchWatcher) Discover(ctx context.Context) (added []BranchState, removed []string, err error) {
	branches, err := ListBranches(ctx, bw.repoPath)
	if err != nil {
		return nil, nil, err
	}
	added, removed = bw.DiscoverFrom(ctx, branches)
	return added, removed, nil
}

// DiscoverFrom is Discover over branch names the caller already listed, so
// one listing serves matching, cap accounting and admission.
func (bw *BranchWatcher) DiscoverFrom(ctx context.Context, branches []string) (added []BranchState, removed []string) {
	matched := MatchBranches(branches, bw.patterns)

	// Also discover existing worktrees that match patterns (created externally).
	worktrees, wtErr := ListWorktrees(ctx, bw.repoPath)
	if wtErr != nil {
		bw.logger.Debug("failed to list worktrees", "error", wtErr)
	}
	wtByBranch := make(map[string]string, len(worktrees))
	for _, wt := range worktrees {
		if wt.Branch != "" {
			wtByBranch[wt.Branch] = wt.Path
		}
	}

	// Add any branches that have external worktrees but weren't in the
	// local branch list (e.g. detached worktrees). A remote source admits
	// only what the remote lists: a worktree supplies a listed branch's path.
	for branch := range wtByBranch {
		if bw.remote != nil {
			break
		}
		if len(MatchBranches([]string{branch}, bw.patterns)) > 0 {
			found := false
			for _, m := range matched {
				if m == branch {
					found = true
					break
				}
			}
			if !found {
				matched = append(matched, branch)
			}
		}
	}

	bw.mu.Lock()
	defer bw.mu.Unlock()
	bw.refreshFailed = nil

	// Detect added branches.
	current := make(map[string]bool, len(matched))
	for _, branch := range matched {
		current[branch] = true
		if _, exists := bw.known[branch]; exists {
			continue
		}
		if len(bw.known) >= bw.maxBranches {
			bw.logger.Warn("max branches reached, skipping",
				"branch", branch,
				"max", bw.maxBranches)
			continue
		}

		wtPath, ok := bw.checkout(ctx, branch, wtByBranch)
		if !ok {
			continue
		}

		state := BranchState{
			Branch:       branch,
			Slug:         BranchSlug(branch),
			WorktreePath: wtPath,
		}
		bw.known[branch] = state
		added = append(added, state)
	}

	// Detect removed branches.
	for branch := range bw.known {
		if !current[branch] {
			removed = append(removed, branch)
		}
	}
	for _, branch := range removed {
		delete(bw.known, branch)
	}

	return added, removed
}

// checkout returns the path of branch's checkout: an existing worktree's,
// or one it creates, first fetching a remote branch with no local branch.
// For a remote, a branch that already had a local branch is fast-forwarded
// to the remote tip; one that cannot be stays at its commit and is recorded
// in refreshFailed. ok is false when the branch cannot be checked out.
// The caller holds bw.mu.
func (bw *BranchWatcher) checkout(ctx context.Context, branch string, wtByBranch map[string]string) (string, bool) {
	wtPath, existed := wtByBranch[branch]
	if !existed {
		var err error
		if bw.remote != nil {
			existed = localBranchExists(ctx, bw.repoPath, branch) // fetched this boot: already the tip
			if err = EnsureRemoteBranch(ctx, bw.repoPath, branch, *bw.remote); err != nil {
				bw.logger.Warn("failed to fetch branch", "branch", branch, "error", err)
				return "", false
			}
		}
		if wtPath, err = EnsureWorktree(ctx, bw.repoPath, branch, bw.worktreeBase); err != nil {
			bw.logger.Warn("failed to ensure worktree", "branch", branch, "error", err)
			return "", false
		}
	}
	if bw.remote != nil && existed {
		if err := RefreshBranch(ctx, wtPath, branch, *bw.remote); err != nil {
			bw.logger.Warn("failed to refresh branch; keeping its checked-out commit",
				"branch", branch, "error", err)
			bw.refreshFailed = append(bw.refreshFailed, branch)
		}
	}
	return wtPath, true
}

// RefreshFailed returns the admitted branches the last DiscoverFrom could
// not fast-forward to their remote tip, in admission order.
func (bw *BranchWatcher) RefreshFailed() []string {
	bw.mu.Lock()
	defer bw.mu.Unlock()
	return append([]string(nil), bw.refreshFailed...)
}

// localBranchExists reports whether refs/heads/<branch> exists in repoPath.
func localBranchExists(ctx context.Context, repoPath, branch string) bool {
	cmd := exec.CommandContext(ctx, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	cmd.Dir = repoPath
	return cmd.Run() == nil
}

// Known returns a snapshot of all currently known branches.
func (bw *BranchWatcher) Known() []BranchState {
	bw.mu.Lock()
	defer bw.mu.Unlock()

	states := make([]BranchState, 0, len(bw.known))
	for _, s := range bw.known {
		states = append(states, s)
	}
	return states
}

// Run starts the periodic discovery loop. It blocks until ctx is cancelled.
// The onChange callback is invoked whenever branches are added or removed.
func (bw *BranchWatcher) Run(ctx context.Context, interval time.Duration, onChange func(added []BranchState, removed []string)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			added, removed, err := bw.Discover(ctx)
			if err != nil {
				bw.logger.Warn("branch discovery failed", "error", err)
				continue
			}
			if len(added) > 0 || len(removed) > 0 {
				onChange(added, removed)
			}
		}
	}
}
