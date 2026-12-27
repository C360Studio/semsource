// Package workspace manages local clones of remote git repositories.
// It provides EnsureRepo, which clones a repository on first use and
// pulls updates on subsequent calls, giving handlers a stable local path.
package workspace

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Options configures optional EnsureRepo behaviour.
type Options struct {
	// Token is a personal access token or app installation token for
	// HTTPS authentication. It is sent only to TokenHosts (see applyAuth),
	// injected through git's environment configuration so it never appears
	// in process listings or on-disk git config. SSH transports never use it.
	Token string

	// TokenHosts lists the hosts (host or host:port) Token may be sent to,
	// over https only. Empty means the token is sent nowhere.
	TokenHosts []string

	// SkipSubmodules disables submodule materialization. The default
	// (false) materializes declared submodule trees after every clone and
	// pull — silent absence is the failure mode this package exists to
	// prevent, so recursion is opt-out, not opt-in.
	SkipSubmodules bool
}

// EnsureRepo clones or pulls a git repository into baseDir/{slug}.
// Returns the local path to the repository.
// If the repository already exists (a .git directory is present), it fetches
// and pulls instead of cloning. The branch parameter is optional; when empty
// the remote's default branch is used.
func EnsureRepo(ctx context.Context, repoURL, branch, baseDir string, opts ...Options) (string, error) {
	if repoURL == "" {
		return "", fmt.Errorf("workspace: repo URL is required")
	}
	if baseDir == "" {
		return "", fmt.Errorf("workspace: base directory is required")
	}
	if err := validateRepoURL(repoURL); err != nil {
		return "", err
	}

	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}

	slug := URLToSlug(repoURL)
	localPath := filepath.Join(baseDir, slug)

	// If .git exists, pull; otherwise clone.
	if _, err := os.Stat(filepath.Join(localPath, ".git")); err == nil {
		if err := reconcileOrigin(ctx, localPath, repoURL); err != nil {
			return localPath, err
		}
		if err := pull(ctx, localPath, branch, opt); err != nil {
			return localPath, err
		}
	} else if err := clone(ctx, repoURL, branch, localPath, opt); err != nil {
		return localPath, err
	}

	if opt.SkipSubmodules {
		return localPath, nil
	}
	return localPath, ensureSubmodules(ctx, localPath, opt)
}

// ensureSubmodules materializes the working trees of every submodule the
// checkout declares, recursively, at the commits its gitlinks pin. It runs
// after both clone and pull so a moved gitlink is synced before ingestion.
//
// The first attempt is shallow (--depth 1). A shallow fetch of a pinned
// commit FAILS when that commit is not the remote branch tip and the server
// does not allow direct SHA fetches — a routine situation for pinned
// submodules. On any failure the whole update is retried without --depth:
// already-materialized submodules are no-ops, so the retry only deepens the
// ones that failed.
func ensureSubmodules(ctx context.Context, repoPath string, opt Options) error {
	if _, err := os.Stat(filepath.Join(repoPath, ".gitmodules")); err != nil {
		return nil // no declared submodules — nothing to materialize
	}

	shallow := exec.CommandContext(ctx, "git", "submodule", "update", "--init", "--recursive", "--depth", "1")
	shallow.Dir = repoPath
	applyAuth(shallow, opt)
	shallowOut, shallowErr := shallow.CombinedOutput()
	if shallowErr == nil {
		return nil
	}

	full := exec.CommandContext(ctx, "git", "submodule", "update", "--init", "--recursive")
	full.Dir = repoPath
	applyAuth(full, opt)
	if out, err := full.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git submodule update: %w\n%s\n(shallow attempt: %v\n%s)",
			err, string(out), shallowErr, string(shallowOut))
	}
	return nil
}

// IsRepoReady checks whether a directory is ready for ingestion.
// It returns nil if the path is usable:
//   - Path has no .git at all (not a git repo — ready as-is)
//   - Path has a .git DIRECTORY containing HEAD (clone complete)
//   - Path has a .git FILE (a worktree or submodule gitlink — see below)
//
// It returns an error if:
//   - Path does not exist
//   - Path has a .git directory but no HEAD (clone in progress)
//   - The working tree is still empty
//
// The .git-as-a-file case is the one worth spelling out. In a git worktree or a
// submodule, .git is not a directory but a one-line file pointing at the real
// gitdir elsewhere ("gitdir: /path/to/.git/worktrees/name"). Probing .git/HEAD
// there can never succeed — it is a path inside a regular file — so treating a
// missing HEAD as "clone in progress" reports a permanently in-flight clone for
// a checkout that is already complete. Callers retry persistently, so the source
// never ingests and the service sits at phase "seeding" forever with the reason
// only visible at debug level.
//
// Git writes the gitlink after the checkout populates, so its presence is itself
// evidence the tree is ready; the working-tree content check below still applies.
func IsRepoReady(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("path not available: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory: %s", path)
	}

	gitDir := filepath.Join(path, ".git")
	gitInfo, err := os.Stat(gitDir)
	if err != nil {
		// No .git — not a git repo, ready to use.
		return nil
	}

	if gitInfo.IsDir() {
		// A real .git directory — HEAD confirms the clone is initialized.
		head := filepath.Join(gitDir, "HEAD")
		if _, err := os.Stat(head); err != nil {
			return fmt.Errorf("git clone in progress: %s (.git exists but HEAD missing)", path)
		}
	}

	// HEAD can exist before checkout completes. Verify the working tree has
	// at least one entry beyond .git to confirm the checkout is done.
	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Errorf("git clone in progress: %s: %w", path, err)
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			return nil // Working tree has content — checkout complete.
		}
	}
	return fmt.Errorf("git clone in progress: %s (working tree empty)", path)
}

// URLToSlug converts a git URL to a filesystem-safe slug.
// Example: "https://github.com/opensensorhub/osh-core" → "github-com-opensensorhub-osh-core"
func URLToSlug(rawURL string) string {
	// Handle SSH shorthand: git@github.com:owner/repo.git → github.com/owner/repo.git
	if strings.HasPrefix(rawURL, "git@") {
		rawURL = strings.TrimPrefix(rawURL, "git@")
		rawURL = strings.Replace(rawURL, ":", "/", 1)
	}

	// Strip .git suffix before any further processing so it is removed
	// regardless of which parse path we take below.
	rawURL = strings.TrimSuffix(rawURL, ".git")

	// Parse as URL to extract host + path.
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		// Fallback: just slugify the whole string.
		return slugify(rawURL)
	}

	combined := parsed.Host + parsed.Path
	return slugify(combined)
}

func clone(ctx context.Context, repoURL, branch, dest string, opt Options) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return fmt.Errorf("workspace: mkdir: %w", err)
	}

	args := []string{"clone", "--depth", "1"}
	if branch != "" {
		if err := validateBranchName(branch); err != nil {
			return err
		}
		args = append(args, "--branch", branch)
	}
	args = append(args, "--", repoURL, dest)

	cmd := exec.CommandContext(ctx, "git", args...)
	applyAuth(cmd, opt)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git clone: %w\n%s", err, string(out))
	}
	return nil
}

// reconcileOrigin points a reused checkout's origin at the admitted URL before
// anything is fetched. The checkout is keyed by URLToSlug, which drops the
// scheme, so a source moved from http:// to https:// reuses the clone made
// under the old form; fetching its saved origin would keep the old transport.
// The slug also folds case and punctuation and drops a ".git" suffix, so two
// distinct repositories (widgets_core and widgets-core, widgets.git and
// widgets) share one key: the origin is rewritten only when it is the admitted
// URL over plain http (sameRepository), and anything else is refused before
// the checkout is touched. The stored value is read without URL rewrites (git
// config, not git remote get-url) and without loss: --null ends it with one
// NUL, the only byte removed, because whitespace can belong to the URL (a
// repository named "widgets" followed by a no-break space is not "widgets").
// Only the checkout path and the admitted URL are logged or returned: a saved
// origin may predate validation and carry a credential.
func reconcileOrigin(ctx context.Context, repoPath, repoURL string) error {
	get := exec.CommandContext(ctx, "git", "config", "--null", "--get", "remote.origin.url")
	get.Dir = repoPath
	out, err := get.Output()
	if err != nil {
		return fmt.Errorf("workspace: read the origin of the checkout at %s (remove or move that checkout): %w", repoPath, err)
	}
	saved, terminated := strings.CutSuffix(string(out), "\x00")
	if !terminated {
		return fmt.Errorf("workspace: read the origin of the checkout at %s (remove or move that checkout): "+
			"git config --null returned no terminating NUL", repoPath)
	}
	if saved == repoURL {
		return nil
	}
	if !sameRepository(saved, repoURL) {
		return fmt.Errorf("workspace: the checkout at %s was cloned from a different repository than the "+
			"configured URL names; remove or move that checkout, or correct the configured URL", repoPath)
	}
	set := exec.CommandContext(ctx, "git", "remote", "set-url", "--", "origin", repoURL)
	set.Dir = repoPath
	if out, err := set.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: point origin at the configured URL: %w\n%s", err, string(out))
	}
	slog.Info("workspace: checkout origin set to the configured URL", "path", repoPath, "url", repoURL)
	return nil
}

// sameRepository reports whether a checkout's saved origin names the
// configured repository: the same URL, or the configured https URL written
// with http://, identical after the scheme. No other difference is treated as
// another form of one repository, because on some git server each can name a
// distinct one: a ".git" suffix or a trailing slash is another path, an ssh or
// scp-like path is resolved by the ssh server (home-relative or absolute)
// rather than the web server, a user part selects an account, and a host,
// port or percent escape is compared as written.
func sameRepository(saved, configured string) bool {
	rest, isHTTPS := strings.CutPrefix(configured, "https://")
	return saved == configured || isHTTPS && saved == "http://"+rest
}

func pull(ctx context.Context, repoPath, branch string, opt Options) error {
	// Fetch latest refs from origin.
	cmd := exec.CommandContext(ctx, "git", "fetch", "origin")
	cmd.Dir = repoPath
	applyAuth(cmd, opt)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git fetch: %w\n%s", err, string(out))
	}

	// Checkout the requested branch if specified.
	if branch != "" {
		if err := validateBranchName(branch); err != nil {
			return err
		}
		cmd = exec.CommandContext(ctx, "git", "checkout", branch)
		cmd.Dir = repoPath
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("workspace: git checkout %s: %w\n%s", branch, err, string(out))
		}
	}

	// Fast-forward pull; fail loudly if the local branch has diverged.
	cmd = exec.CommandContext(ctx, "git", "pull", "--ff-only")
	cmd.Dir = repoPath
	applyAuth(cmd, opt)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git pull: %w\n%s", err, string(out))
	}
	return nil
}

// applyAuth configures token authentication on a git command. The token is
// injected through GIT_CONFIG_* environment variables (Git 2.31+), so it
// applies to this command only and never reaches a command line or on-disk
// configuration.
//
// The Authorization header is configured once per listed host, scoped to
// https://<host>/, and never unscoped: git matches http.<url>.* against the
// remote it fetches, so a remote or submodule on any other host, and every
// plain-http or ssh transport, receives no token. The repository URL plays no
// part, so whoever registers a source cannot choose where the token goes.
//
// Redirects are refused for the same hosts. Git drops the header on the
// redirected request but sends it on every later request to the new location,
// so following one would hand the token to a host nobody listed. A renamed
// repository on a listed host fails until its URL is updated.
func applyAuth(cmd *exec.Cmd, opt Options) {
	if opt.Token == "" || len(opt.TokenHosts) == 0 {
		return
	}
	env := append(os.Environ(),
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", 2*len(opt.TokenHosts)),
		"GIT_TERMINAL_PROMPT=0",
	)
	for i, host := range opt.TokenHosts {
		header, redirects := 2*i, 2*i+1
		env = append(env,
			fmt.Sprintf("GIT_CONFIG_KEY_%d=http.https://%s/.extraheader", header, host),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=Authorization: bearer %s", header, opt.Token),
			fmt.Sprintf("GIT_CONFIG_KEY_%d=http.https://%s/.followRedirects", redirects, host),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=false", redirects),
		)
	}
	cmd.Env = env
}

// validateBranchName rejects branch names that could be interpreted as git flags.
func validateBranchName(branch string) error {
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("workspace: invalid branch name %q: must not start with '-'", branch)
	}
	return nil
}

// validateRepoURL rejects a repository URL git would parse as an option. The
// "--" before the URL in clone and ls-remote already ends option parsing;
// this refuses the value before any git process starts. The URL is not
// echoed: it may carry credentials. Which transports are accepted is decided
// at admission (config.ValidateGitURL); this package stays transport-agnostic.
func validateRepoURL(repoURL string) error {
	if strings.HasPrefix(repoURL, "-") {
		return fmt.Errorf("workspace: invalid repo URL: must not start with '-'")
	}
	return nil
}

// ResolveDefaultBranch returns the remote's default branch by running
// `git ls-remote --symref <url> HEAD` and parsing the symref. Avoids the
// hardcoded "main" assumption that breaks pre-rename repos (master),
// custom defaults (develop, trunk), or repos that have switched defaults.
//
// repoURL may be any form git understands: https://, git://, ssh://,
// git@host:path, or a local filesystem path; one beginning with a hyphen is
// refused. Admission decides which forms reach here (config.ValidateGitURL).
//
// token is sent only to tokenHosts, as Options.TokenHosts describes; with
// none it is sent nowhere.
//
// When git is unreachable, the URL is unauthenticated, or the remote's
// HEAD does not resolve to a refs/heads/* target (e.g. a detached default
// or an empty repo), the function returns an error and the caller should
// fall back to the static default rather than blocking the workflow.
func ResolveDefaultBranch(ctx context.Context, repoURL, token string, tokenHosts ...string) (string, error) {
	if repoURL == "" {
		return "", fmt.Errorf("workspace: repo URL is required")
	}
	if err := validateRepoURL(repoURL); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--symref", "--", repoURL, "HEAD")
	applyAuth(cmd, Options{Token: token, TokenHosts: tokenHosts})
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("workspace: git ls-remote --symref -- %s HEAD: %w\n%s", repoURL, err, string(out))
	}
	return parseSymrefHEAD(string(out))
}

// parseSymrefHEAD extracts the branch name from `git ls-remote --symref`
// output. The first line is shaped like:
//
//	ref: refs/heads/<branch>\tHEAD
//
// Older or unusual servers may put the symref line later, so scan all
// lines rather than assuming line 0.
func parseSymrefHEAD(out string) (string, error) {
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "ref: ")
		if !ok {
			continue
		}
		// Format: "ref: refs/heads/<name>\tHEAD" — split on tab/whitespace,
		// keep the ref target.
		ref := strings.SplitN(rest, "\t", 2)[0]
		ref = strings.Fields(ref)[0]
		branch, ok := strings.CutPrefix(ref, "refs/heads/")
		if !ok {
			// HEAD points somewhere unusual (e.g. refs/tags/* or detached);
			// we cannot map this to a clonable branch.
			return "", fmt.Errorf("workspace: HEAD symref %q is not under refs/heads/", ref)
		}
		return branch, nil
	}
	return "", fmt.Errorf("workspace: no symref for HEAD in ls-remote output")
}

// BranchSlug converts a branch name to a filesystem-safe slug.
// Example: "scenario/auth-flow" → "scenario-auth-flow"
func BranchSlug(branch string) string {
	return slugify(branch)
}

// WorktreeInfo describes a git worktree.
type WorktreeInfo struct {
	Path   string // absolute filesystem path
	Branch string // branch name (empty for detached HEAD)
}

// ListBranches returns all local branch names in the repository at repoPath,
// which must be that repository's top level: git would otherwise list an
// enclosing repository's branches, and every discovery path (boot expansion,
// the watcher's rescans, the restart probe) starts here (#507).
func ListBranches(ctx context.Context, repoPath string) ([]string, error) {
	if err := RequireRepoRoot(ctx, repoPath); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", "for-each-ref", "--format=%(refname:short)", "refs/heads/")
	cmd.Dir = repoPath
	out, err := gitStdout(cmd, "git for-each-ref")
	if err != nil {
		return nil, err
	}
	// One name per line, as git stores it: a ref name holds no newline, and
	// any other whitespace in it (a no-break space) belongs to the name.
	var branches []string
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if line != "" {
			branches = append(branches, line)
		}
	}
	return branches, nil
}

// ListRemoteBranches returns the branch names the remote at repoURL
// advertises (git ls-remote --heads), in git's order, which sorts them by
// name as for-each-ref does. It reads nothing on disk, so a caller that
// works on a checkout checks that checkout separately (RequireRepoRoot).
// Only standard output is parsed; a URL beginning with a hyphen is refused,
// and the token goes only to opt.TokenHosts (applyAuth).
func ListRemoteBranches(ctx context.Context, repoURL string, opt Options) ([]string, error) {
	if repoURL == "" {
		return nil, fmt.Errorf("workspace: repo URL is required")
	}
	if err := validateRepoURL(repoURL); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--heads", "--", repoURL)
	applyAuth(cmd, opt)
	out, err := gitStdout(cmd, "git ls-remote --heads")
	if err != nil {
		return nil, err
	}
	// Each line is "<object id>\trefs/heads/<name>"; a ref name holds no tab
	// or newline, and any other whitespace belongs to the name.
	var branches []string
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		_, ref, ok := strings.Cut(line, "\t")
		if name, isHead := strings.CutPrefix(ref, "refs/heads/"); ok && isHead && name != "" {
			branches = append(branches, name)
		}
	}
	return branches, nil
}

// EnsureRemoteBranch makes branch a local branch of the checkout at
// repoPath that tracks origin's branch of the same name, so a worktree can
// be added for it and a later git pull --ff-only in that worktree fetches
// it. A branch that already exists locally is left alone. Otherwise only
// that branch is fetched, at depth 1 as the clone is, and the local branch
// is created from FETCH_HEAD with branch.<name>.remote and .merge set by
// hand: no fetch refspec is added, because a refspec naming a branch later
// deleted upstream makes every git fetch origin in the checkout fail (#303).
func EnsureRemoteBranch(ctx context.Context, repoPath, branch string, opt Options) error {
	if err := validateBranchName(branch); err != nil {
		return err
	}
	exists := exec.CommandContext(ctx, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	exists.Dir = repoPath
	if exists.Run() == nil {
		return nil
	}
	fetch := exec.CommandContext(ctx, "git", "fetch", "--depth", "1", "origin", "refs/heads/"+branch)
	fetch.Dir = repoPath
	applyAuth(fetch, opt)
	if out, err := fetch.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git fetch %s: %w\n%s", branch, err, string(out))
	}
	for _, args := range [][]string{
		{"branch", branch, "FETCH_HEAD"},
		{"config", "branch." + branch + ".remote", "origin"},
		{"config", "branch." + branch + ".merge", "refs/heads/" + branch},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = repoPath
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("workspace: git %s: %w\n%s", args[0], err, string(out))
		}
	}
	return nil
}

// CheckoutBranch puts the checkout at repoPath on branch, fetching it as
// EnsureRemoteBranch does when it has no local branch. A checkout already on branch is left alone. Boot uses it to
// return a remote multi-branch source's checkout to the remote default before
// discovery, which would otherwise reuse the checkout for whichever branch it
// holds (#911). It fails when another worktree holds branch.
func CheckoutBranch(ctx context.Context, repoPath, branch string, opt Options) error {
	if err := validateBranchName(branch); err != nil {
		return err
	}
	head := exec.CommandContext(ctx, "git", "symbolic-ref", "--quiet", "--short", "HEAD")
	head.Dir = repoPath
	if out, err := head.Output(); err == nil && strings.TrimSpace(string(out)) == branch {
		return nil
	} // a detached HEAD is switched too
	if err := EnsureRemoteBranch(ctx, repoPath, branch, opt); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "checkout", branch)
	cmd.Dir = repoPath
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git checkout %s: %w\n%s", branch, err, string(out))
	}
	slog.Info("workspace: checkout switched to branch", "path", repoPath, "branch", branch)
	return nil
}

// FollowBranchFetch points a single-branch clone's fetch mapping at branch. A
// clone made with --depth 1 (--branch X) fetches only
// +refs/heads/X:refs/remotes/origin/X; once the checkout is moved to another
// branch, deleting X on the remote makes every git fetch origin fail. Only
// that one generated mapping is replaced: any other configuration (several
// mappings, a wildcard, other names) is the operator's and is kept.
func FollowBranchFetch(ctx context.Context, repoPath, branch string) error {
	if err := validateBranchName(branch); err != nil {
		return err
	}
	get := exec.CommandContext(ctx, "git", "config", "--get-all", "remote.origin.fetch")
	get.Dir = repoPath
	out, err := get.Output()
	if err != nil {
		return nil // no mapping configured: nothing pinned
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 1 {
		return nil
	}
	old, ok := strings.CutPrefix(lines[0], "+refs/heads/")
	if !ok {
		return nil
	}
	head, tracking, ok := strings.Cut(old, ":refs/remotes/origin/")
	if !ok || head != tracking || strings.Contains(head, "*") || head == branch {
		return nil
	}
	set := exec.CommandContext(ctx, "git", "config", "--replace-all", "remote.origin.fetch",
		"+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	set.Dir = repoPath
	if out, err := set.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git config remote.origin.fetch: %w\n%s", err, string(out))
	}
	slog.Info("workspace: clone's fetch mapping follows the checked-out branch", "path", repoPath, "from", head, "branch", branch)
	return nil
}

// RefreshBranch fast-forwards the checkout at checkoutPath, which must have
// branch checked out, to the tip of origin's refs/heads/<branch>. It fetches
// that one ref with --refmap= so no remote-tracking ref moves (a configured
// mapping would otherwise update origin/<branch>, racing the parent clone's
// own fetch), and never runs git pull, which fetches every mapped ref. The
// branch is checked right before the merge, so an operator who switched the
// checkout to another branch never has that branch fast-forwarded. After the
// merge HEAD must be the fetched tip: --ff-only succeeds when HEAD is ahead,
// which is a remote that rewound (#545 review round 1).
func RefreshBranch(ctx context.Context, checkoutPath, branch string, opt Options) error {
	if err := validateBranchName(branch); err != nil {
		return err
	}
	if err := RequireRepoRoot(ctx, checkoutPath); err != nil {
		return err
	}
	fetch := exec.CommandContext(ctx, "git", "fetch", "--refmap=", "origin", "refs/heads/"+branch)
	fetch.Dir = checkoutPath
	applyAuth(fetch, opt)
	if out, err := fetch.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git fetch %s: %w\n%s", branch, err, string(out))
	}
	// The full ref, not --abbrev-ref, which prints heads/<b> when a tag of
	// the same name exists (a maintenance branch v1 beside its tag v1). A
	// detached HEAD has no symbolic ref and fails closed.
	out, err := gitOutput(ctx, checkoutPath, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return fmt.Errorf("workspace: checkout %s is not on a branch (%v): nothing merged", checkoutPath, err)
	}
	if current := strings.TrimSuffix(out, "\n"); current != "refs/heads/"+branch {
		return fmt.Errorf("workspace: checkout %s is on %q, not %q: nothing merged", checkoutPath, strings.TrimPrefix(current, "refs/heads/"), branch)
	}
	merge := exec.CommandContext(ctx, "git", "merge", "--ff-only", "FETCH_HEAD")
	merge.Dir = checkoutPath
	if out, err := merge.CombinedOutput(); err != nil {
		return fmt.Errorf("workspace: git merge --ff-only %s: %w\n%s", branch, err, string(out))
	}
	head, err := revParse(ctx, checkoutPath, "HEAD")
	if err != nil {
		return err
	}
	tip, err := revParse(ctx, checkoutPath, "FETCH_HEAD")
	if err != nil {
		return err
	}
	if head != tip {
		return fmt.Errorf("workspace: %s HEAD %.7s is not the remote tip %.7s: the remote rewound or diverged, or the checkout has commits the remote branch lacks; nothing was changed",
			branch, head, tip)
	}
	return nil
}

// revParse prints git rev-parse's answer for args in dir.
func revParse(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"rev-parse"}, args...)...)
	cmd.Dir = dir
	out, err := gitStdout(cmd, "git rev-parse "+strings.Join(args, " "))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ReconcileOrigin points the checkout's origin at repoURL, or refuses a
// checkout cloned from a different repository (reconcileOrigin). Boot
// discovery runs it once before it lists, fetches or adds worktrees for a
// remote multi-branch source's checkout.
func ReconcileOrigin(ctx context.Context, repoPath, repoURL string) error {
	return reconcileOrigin(ctx, repoPath, repoURL)
}

// gitStdout runs cmd and returns its standard output alone. Standard error
// joins only the error, so a warning git prints is never parsed as data.
func gitStdout(cmd *exec.Cmd, what string) ([]byte, error) {
	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = ee.Stderr
		}
		return nil, fmt.Errorf("workspace: %s: %w\n%s", what, err, stderr)
	}
	return out, nil
}

// ListWorktrees returns all worktrees for the repository at repoPath.
func ListWorktrees(ctx context.Context, repoPath string) ([]WorktreeInfo, error) {
	// -z ends each field with NUL: a path may hold a newline, which the
	// line-oriented porcelain prints unquoted.
	cmd := exec.CommandContext(ctx, "git", "worktree", "list", "--porcelain", "-z")
	cmd.Dir = repoPath
	out, err := gitStdout(cmd, "git worktree list")
	if err != nil {
		return nil, err
	}

	var worktrees []WorktreeInfo
	var current WorktreeInfo
	for _, line := range strings.Split(string(out), "\x00") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			current = WorktreeInfo{Path: strings.TrimPrefix(line, "worktree ")}
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimPrefix(line, "branch ")
			current.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "":
			if current.Path != "" {
				worktrees = append(worktrees, current)
				current = WorktreeInfo{}
			}
		}
	}
	// Flush final block if output did not end with a blank line.
	if current.Path != "" {
		worktrees = append(worktrees, current)
	}
	return worktrees, nil
}

// MatchBranches returns branches that match any of the given glob patterns.
// Uses filepath.Match semantics for each pattern.
func MatchBranches(branches []string, patterns []string) []string {
	var matched []string
	for _, branch := range branches {
		for _, pattern := range patterns {
			ok, err := filepath.Match(pattern, branch)
			if err == nil && ok {
				matched = append(matched, branch)
				break
			}
		}
	}
	return matched
}

// EnsureWorktree ensures a git worktree exists for the given branch.
// If a worktree for the branch already exists (created externally or by a
// previous call), returns its path. Otherwise creates one at
// worktreeDir/{BranchSlug(branch)}.
// repoPath is the path to the main repository (or any existing worktree).
func EnsureWorktree(ctx context.Context, repoPath, branch, worktreeDir string) (string, error) {
	if err := validateBranchName(branch); err != nil {
		return "", err
	}

	worktrees, err := ListWorktrees(ctx, repoPath)
	if err != nil {
		return "", err
	}
	for _, wt := range worktrees {
		if wt.Branch == branch {
			return wt.Path, nil
		}
	}

	// git runs in repoPath, so a relative destination would be created under
	// the checkout while the caller reads it from the process's working
	// directory: resolve it here and hand git and the caller the same path.
	dest, err := filepath.Abs(filepath.Join(worktreeDir, BranchSlug(branch)))
	if err != nil {
		return "", fmt.Errorf("workspace: resolve worktree path: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "worktree", "add", dest, branch)
	cmd.Dir = repoPath
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("workspace: git worktree add: %w\n%s", err, string(out))
	}
	// git lists a worktree by its resolved path, which the next boot reuses
	// (above); return that form now so both boots name the same checkout.
	if resolved, err := filepath.EvalSymlinks(dest); err == nil {
		dest = resolved
	}
	return dest, nil
}

// IsPathReady reports whether an ingestion path is ready to read, for sources
// whose configuration legitimately names FILES as well as directories
// (doc-source takes "README.md", cfgfile-source takes "go.mod").
//
// A directory delegates to IsRepoReady, because a directory may be a git
// checkout still being populated. A regular file that exists is ready by
// definition: git writes a file's content as part of the checkout, so its
// presence is already the evidence IsRepoReady's directory probes go looking
// for.
//
// Why this exists as a separate function rather than a relaxation of
// IsRepoReady: IsRepoReady is documented as a directory check and ast-source and
// git-source depend on that — for them a non-directory IS the error. Passing a
// file path to it was a category error at the call site, and it was silent
// because the resulting failure only appeared at debug level while the caller
// retried persistently. Under semstreams beta.158 the manager still came up, so
// the source merely never ingested; beta.159's component-start barrier makes the
// same condition fail the whole boot (#719, fail-closed boot).
func IsPathReady(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("path not available: %w", err)
	}
	if info.IsDir() {
		return IsRepoReady(path)
	}
	return nil
}

// slugify converts an arbitrary string into a lowercase, hyphen-separated
// filesystem-safe identifier. Consecutive hyphens are collapsed, and leading
// or trailing hyphens are stripped.
func slugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	result := b.String()
	for strings.Contains(result, "--") {
		result = strings.ReplaceAll(result, "--", "-")
	}
	return strings.Trim(result, "-")
}
