// Package git implements the SourceHandler for git repositories.
// It clones or opens local repos, walks commit history, and emits
// commit/author/branch entity states for the git-source processor.
package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/workspace"
)

// Config controls Handler behaviour.
type Config struct {
	// PollInterval is how often Watch polls for new commits.
	// Default: 30s.
	PollInterval time.Duration

	// MaxCommits caps the number of commits ingested per Ingest call.
	// 0 means unlimited.
	MaxCommits int

	// WorkspaceDir is the base directory used when auto-cloning remote
	// repositories. Required when a source provides only a URL (no local path).
	// Defaults to the value inherited from config.Config.WorkspaceDir.
	WorkspaceDir string

	// Token is a personal access token or GitHub App installation token
	// for authenticating HTTPS clones of private repositories. When set,
	// it is passed to the workspace package via GIT_CONFIG environment
	// variables. SSH URLs ignore the token and rely on the user's SSH agent.
	Token string

	// TokenHosts lists the hosts Token may be sent to, over https only
	// (config.GitTokenHosts). Empty means the token is sent nowhere.
	TokenHosts []string

	// Authority is the effective deployment authority used when building typed EntityState values
	// via IngestEntityStates. Required for the typed states the git-source processor publishes.
	Authority entityid.Authority

	// BranchSlug, when non-empty, scopes entity IDs to a specific branch.
	// Used in multi-branch mode to prevent entity ID collisions across branches.
	BranchSlug string

	// SkipSubmodules disables submodule materialization on clone/pull.
	// Default (false) materializes declared submodule trees.
	SkipSubmodules bool

	// Logger, when non-nil, receives structured logs from Watch/pollLoop
	// operations. Without a logger, polling errors are invisible — the handler
	// silently skips failed ticks. Pass the component's logger here so poll
	// failures surface in the operational log.
	Logger *slog.Logger
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		PollInterval: 30 * time.Second,
		MaxCommits:   0,
	}
}

// Handler implements handler.SourceHandler for git sources.
// It is safe for concurrent use.
type Handler struct {
	cfg Config

	// watchErrors counts errors that would otherwise be swallowed: polling
	// loop failures (headCommitSHA, Ingest during a poll tick) and commit,
	// author or branch entities refused because their ID cannot fit. Readable via
	// WatchErrorCount so the owning component can surface the value in its
	// status report.
	watchErrors atomic.Int64

	// submodules is the latest probe result (see probeSubmodules), read by
	// the owning component for its status report.
	subMu      sync.RWMutex
	submodules *workspace.SubmoduleInventory

	// fresh is what the owning component reports as this source's freshness
	// (#541): written by IngestSeed and pollLoop, read through Freshness.
	freshMu sync.Mutex
	fresh   Freshness

	// rebuildHook, when set by a test (export_test.go), fails a poll's
	// rebuild after its fetch succeeded. Nil in production.
	rebuildHook atomic.Pointer[func() error]
}

// Freshness is a git source's freshness for its status report (#541).
type Freshness struct {
	// Head is the full SHA used to build the states this source last handed
	// to publication: the seed's, then each poll's whose change event was
	// handed off. Never a HEAD read for status.
	Head string
	// FetchedAt is when a URL-only source last fetched successfully: the
	// seed's clone or pull, then each poll whose fetch, fast-forward and
	// upstream-tip check succeeded. Zero for a path source.
	FetchedAt time.Time
	// PollError is the cause of the active poll failure, empty once a poll
	// succeeds fully; PollErrorAt is when it failed.
	PollError   string
	PollErrorAt time.Time
}

// Freshness returns a snapshot of this source's freshness.
func (h *Handler) Freshness() Freshness {
	h.freshMu.Lock()
	defer h.freshMu.Unlock()
	return h.fresh
}

// updateFreshness applies f to the snapshot under its lock.
func (h *Handler) updateFreshness(f func(*Freshness)) {
	h.freshMu.Lock()
	f(&h.fresh)
	h.freshMu.Unlock()
}

// pollFailed records the active poll failure; the counter and log stay with
// the caller.
func (h *Handler) pollFailed(err error) {
	h.updateFreshness(func(f *Freshness) {
		f.PollError = err.Error()
		f.PollErrorAt = time.Now().UTC()
	})
}

// New creates a Handler with the given configuration.
func New(cfg Config) *Handler {
	return &Handler{cfg: cfg}
}

// WatchErrorCount returns the cumulative number of errors encountered by the
// polling watch loop plus the commit, author and branch entities refused for
// an ID that cannot fit.
func (h *Handler) WatchErrorCount() int64 {
	return h.watchErrors.Load()
}

// logger returns the configured logger or slog.Default() when none is set.
func (h *Handler) logger() *slog.Logger {
	if h.cfg.Logger != nil {
		return h.cfg.Logger
	}
	return slog.Default()
}

// SourceType implements handler.SourceHandler.
func (h *Handler) SourceType() string { return handler.SourceTypeGit }

// Supports implements handler.SourceHandler.
func (h *Handler) Supports(cfg handler.SourceConfig) bool {
	return cfg.GetType() == handler.SourceTypeGit
}

// Ingest resolves the local repo path (cloning if necessary), walks its commit
// log, and returns RawEntity values for commits, authors, and the current branch.
// When a URL is configured without a local path, EnsureRepo clones the repository
// into WorkspaceDir on the first call and pulls on subsequent calls.
func (h *Handler) Ingest(ctx context.Context, cfg handler.SourceConfig) ([]handler.RawEntity, error) {
	return h.ingestRaw(ctx, cfg, headRef{})
}

// ingestRaw is Ingest built at ref, or at the checkout's branch and commit
// read once as a pair when ref is zero: the commit walk and the branch state
// name one branch and one commit even if the checkout moves or switches
// branch while it runs (#558 review rounds 1 and 2).
func (h *Handler) ingestRaw(ctx context.Context, cfg handler.SourceConfig, ref headRef) ([]handler.RawEntity, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	repoPath, err := h.resolveRepoPath(ctx, cfg)
	if err != nil {
		return nil, err
	}

	// Derive a stable system slug — from the URL when available so entity IDs
	// are identical across machines regardless of where the repo was cloned.
	system := h.systemSlug(cfg)

	ref, err = refOrHead(ctx, repoPath, ref)
	if err != nil {
		return nil, err
	}
	branch, head := ref.Branch, ref.SHA

	// Walk commit log from that revision.
	commits, err := listCommits(ctx, repoPath, head, h.cfg.MaxCommits)
	if err != nil {
		return nil, fmt.Errorf("git handler: list commits: %w", err)
	}

	var entities []handler.RawEntity
	seenAuthors := make(map[string]bool)

	for _, c := range commits {
		commitEntity := BuildCommitEntity(c.sha, c.authorFull, c.subject, system)
		// Add file-touch edges.
		for _, f := range c.files {
			commitEntity.Edges = append(commitEntity.Edges, handler.RawEdge{
				FromHint: c.sha,
				ToHint:   f,
				EdgeType: "touches",
			})
		}
		// Add authored-by edge.
		commitEntity.Edges = append(commitEntity.Edges, handler.RawEdge{
			FromHint: c.sha,
			ToHint:   c.authorEmail,
			EdgeType: "authored_by",
		})
		entities = append(entities, commitEntity)

		// One author entity per unique email.
		if !seenAuthors[c.authorEmail] {
			seenAuthors[c.authorEmail] = true
			entities = append(entities, BuildAuthorEntity(c.authorName, c.authorEmail, system))
		}
	}

	// Branch entity.
	entities = append(entities, BuildBranchEntity(branch, head, system))

	return entities, nil
}

// IngestEntityStates resolves the repo path, walks commit history, and returns
// fully-typed entity states that embed vocabulary-predicate triples directly.
// The authority parameter is the effective org/platform
// pair established at boot and used in the 6-part entity ID.
func (h *Handler) IngestEntityStates(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority) ([]*handler.EntityState, error) {
	states, _, _, err := h.ingestStates(ctx, cfg, authority, headRef{})
	return states, err
}

// Seed is what a successful seed hands its source's poll loop (#549): the
// resolved checkout and the HEAD the branch state was built from. It says
// nothing about which of the states reached the graph.
type Seed struct {
	RepoPath string
	// Branch and Head are the branch name and the commit it resolved to,
	// read as one pair (readHeadRef); Branch is "HEAD" when detached.
	Branch string
	Head   string
}

// IngestSeed is IngestEntityStates that also returns the Seed for
// WatchSeeded, so the first poll compares against the HEAD this ingest built
// the branch state from rather than one read after it. It is the seed's entry
// point, so it also records the seed in Freshness: the HEAD its states were
// built from and, for a URL-only source, when its clone or pull succeeded.
func (h *Handler) IngestSeed(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority) ([]*handler.EntityState, Seed, error) {
	states, seed, resolvedAt, err := h.ingestStates(ctx, cfg, authority, headRef{})
	// A clone or pull that succeeded is a successful fetch even when the
	// build after it fails (#558 review round 1); Head waits for a build.
	h.updateFreshness(func(f *Freshness) {
		if cfg.GetPath() == "" && !resolvedAt.IsZero() {
			f.FetchedAt = resolvedAt
		}
		if err == nil {
			f.Head = seed.Head
		}
	})
	if err != nil {
		return nil, Seed{}, err
	}
	return states, seed, nil
}

// ingestStates builds the entity states for cfg's checkout at ref, or at its
// branch and commit read once as a pair when ref is zero, and returns the Seed and when the checkout
// was resolved (for a URL-only source, when its clone or pull completed).
// The resolution time is returned even when a later step fails. It records
// nothing in Freshness: a poll's rebuild calls it too, and records only once
// its event is handed off.
func (h *Handler) ingestStates(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority, ref headRef) ([]*handler.EntityState, Seed, time.Time, error) {
	if err := authority.Validate(); err != nil {
		return nil, Seed{}, time.Time{}, err
	}
	if err := ctx.Err(); err != nil {
		return nil, Seed{}, time.Time{}, err
	}

	repoPath, err := h.resolveRepoPath(ctx, cfg)
	if err != nil {
		return nil, Seed{}, time.Time{}, err
	}
	resolvedAt := time.Now().UTC()

	system := h.systemSlug(cfg)
	now := time.Now().UTC()

	ref, err = refOrHead(ctx, repoPath, ref)
	if err != nil {
		return nil, Seed{}, resolvedAt, err
	}
	branch, head := ref.Branch, ref.SHA

	commits, err := listCommits(ctx, repoPath, head, h.cfg.MaxCommits)
	if err != nil {
		return nil, Seed{}, resolvedAt, fmt.Errorf("git handler: list commits: %w", err)
	}

	var states []*handler.EntityState
	// authorIDs maps each email to its author entity ID, or to "" when that ID
	// was refused, so the authored-by triple names exactly the published ID.
	authorIDs := make(map[string]string)

	for _, c := range commits {
		authorID, seen := authorIDs[c.authorEmail]
		if !seen {
			ae, err := newAuthorEntity(authority, c.authorName, c.authorEmail, system, now)
			if err != nil {
				h.refuse(repoPath, err)
			} else {
				authorID = ae.ID
				states = append(states, ae.EntityState())
			}
			authorIDs[c.authorEmail] = authorID
		}

		// A commit whose full-SHA ID cannot fit is refused whole: no
		// entity, and nothing else names it.
		ce, err := newCommitEntity(authority, c.sha, c.authorFull, c.subject, system, now)
		if err != nil {
			h.refuse(repoPath, err)
			continue
		}
		ce.TouchedFiles = c.files
		ce.TouchesOmitted = c.touchesOmitted
		ce.AuthorID = authorID
		states = append(states, ce.EntityState())
	}

	be, err := newBranchEntity(authority, branch, head, system, now)
	if err != nil {
		h.refuse(repoPath, err)
	} else {
		states = append(states, be.EntityState())
	}

	return states, Seed{RepoPath: repoPath, Branch: branch, Head: head}, resolvedAt, nil
}

// refuse records a commit whose full-SHA ID cannot fit, or an author or
// branch whose ID cannot fit even hashed: the entity is not published, the
// refusal is counted and the name logged.
func (h *Handler) refuse(repoPath string, err error) {
	h.watchErrors.Add(1)
	h.logger().Warn("git handler: entity refused, its ID cannot fit the entity-ID limit",
		"repo", repoPath, "error", err)
}

// Watch starts a polling loop that emits a ChangeEvent whenever the HEAD
// commit SHA changes. Returns (nil, nil) when watching is not enabled.
// The returned channel is closed when ctx is cancelled.
func (h *Handler) Watch(ctx context.Context, cfg handler.SourceConfig) (<-chan handler.ChangeEvent, error) {
	if !cfg.IsWatchEnabled() {
		return nil, nil
	}

	repoPath, err := h.resolveRepoPath(ctx, cfg)
	if err != nil {
		return nil, err
	}

	ch := make(chan handler.ChangeEvent, 4)
	go h.pollLoop(ctx, cfg, repoPath, headRef{}, ch)
	return ch, nil
}

// WatchSeeded starts the poll loop of a source its seed has just ingested, on
// the seed's checkout and from the HEAD the seed built the branch state from
// (#549). Unlike Watch it does not resolve the checkout again, so it never
// contacts the remote: a commit that lands between the seed and this call is
// a change on the first poll, and a remote that is down now is a failed poll,
// not a watch that never starts. Returns (nil, nil) when watching is not
// enabled.
func (h *Handler) WatchSeeded(ctx context.Context, cfg handler.SourceConfig, seed Seed) (<-chan handler.ChangeEvent, error) {
	if !cfg.IsWatchEnabled() {
		return nil, nil
	}
	if seed.RepoPath == "" || seed.Head == "" {
		return nil, fmt.Errorf("git handler: a seeded watch needs the seed's checkout and HEAD")
	}

	ch := make(chan handler.ChangeEvent, 4)
	go h.pollLoop(ctx, cfg, seed.RepoPath, headRef{Branch: seed.Branch, SHA: seed.Head}, ch)
	return ch, nil
}

// pollLoop polls the repo for HEAD changes and sends ChangeEvents. A source
// with only a URL owns its checkout, so each tick first fetches and
// fast-forwards it; without that the checkout stays at the boot pull (#540).
// The first comparison is against baseline, or against HEAD as the loop
// starts when baseline is empty (a watch with no seed, #549).
func (h *Handler) pollLoop(ctx context.Context, cfg handler.SourceConfig, repoPath string, baseline headRef, ch chan<- handler.ChangeEvent) {
	defer close(ch)
	repoURL := cfg.GetURL()
	remote := cfg.GetPath() == ""
	// A remote multi-branch source's branch carries its URL, its checkout as
	// the path and a branch slug; it may need to follow its branch (followBranch).
	branchChild := !remote && repoURL != "" && h.cfg.BranchSlug != ""
	fetchFailing := false // the seed's or Watch's pull succeeded before the loop started

	ticker := time.NewTicker(h.cfg.PollInterval)
	defer ticker.Stop()

	logger := h.logger()

	// Record the initial branch and commit so we only fire on changes.
	last := baseline
	if last == (headRef{}) {
		var initErr error
		last, initErr = rootedHeadRef(ctx, repoPath)
		if initErr != nil {
			h.watchErrors.Add(1)
			h.pollFailed(initErr)
			logger.Warn("git watch: failed to read initial HEAD",
				"repo", repoPath, "error", initErr)
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fetched := remote
			var err error
			switch {
			case remote:
				err = h.followRemote(ctx, cfg, repoPath)
			case branchChild:
				fetched, err = h.followBranch(ctx, cfg, repoPath)
			}
			if fetched || err != nil {
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					// Every failed poll is counted; the log marks only the
					// transitions (runtime-telemetry: log severity by consequence).
					// A fetch, fast-forward or tip failure keeps FetchedAt.
					h.watchErrors.Add(1)
					h.pollFailed(err)
					if !fetchFailing {
						fetchFailing = true
						logger.Warn("git watch: fetch from the remote failed; retrying each poll",
							"repo", repoPath, "url", repoURL, "error", err)
					}
					continue
				}
				h.updateFreshness(func(f *Freshness) { f.FetchedAt = time.Now().UTC() })
				if fetchFailing {
					fetchFailing = false
					logger.Info("git watch: fetch from the remote recovered",
						"repo", repoPath, "url", repoURL)
				}
			}
			current, err := rootedHeadRef(ctx, repoPath)
			if err != nil {
				h.watchErrors.Add(1)
				h.pollFailed(err)
				logger.Warn("git watch: failed to read HEAD on tick",
					"repo", repoPath, "error", err)
				continue
			}
			if current == last {
				// A fully successful poll with nothing to publish.
				h.updateFreshness(func(f *Freshness) { f.PollError, f.PollErrorAt = "", time.Time{} })
				continue
			}

			// last advances only once the HEAD change is built, so a
			// failed build is retried on the next tick (#355).
			// Re-ingest the repo to get updated entities.
			// Populate both Entities and EntityStates; the git-source
			// processor publishes EntityStates and does not read Entities.
			// The URL rides along so systemSlug matches the seed (#350).
			// Both rebuilds are pinned to current, the branch and commit read
			// as one pair, so the event, the next baseline and Freshness name
			// one branch and one commit even if the checkout moves or switches
			// branch meanwhile (#558 review rounds 1 and 2); a later move is
			// the next poll's change.
			lc := &localCfg{path: repoPath, url: repoURL}
			var entities []handler.RawEntity
			if hook := h.rebuildHook.Load(); hook != nil {
				err = (*hook)()
			}
			if err == nil {
				entities, err = h.ingestRaw(ctx, lc, current)
			}
			if err != nil {
				h.watchErrors.Add(1)
				h.pollFailed(err)
				logger.Warn("git watch: re-ingest after HEAD change failed",
					"repo", repoPath, "new_sha", current.SHA, "error", err)
				continue
			}
			var entityStates []*handler.EntityState
			if h.cfg.Authority.Org != "" {
				entityStates, _, _, err = h.ingestStates(ctx, lc, h.cfg.Authority, current)
				if err != nil {
					h.watchErrors.Add(1)
					h.pollFailed(err)
					logger.Warn("git watch: building entity states after HEAD change failed",
						"repo", repoPath, "new_sha", current.SHA, "error", err)
					continue
				}
			}
			last = current

			select {
			case ch <- handler.ChangeEvent{
				Path:         repoPath,
				Operation:    handler.OperationModify,
				Timestamp:    time.Now(),
				Entities:     entities,
				EntityStates: entityStates,
			}:
				// Handed off: these states are what the source publishes next.
				h.updateFreshness(func(f *Freshness) {
					f.Head = current.SHA
					f.PollError, f.PollErrorAt = "", time.Time{}
				})
			case <-ctx.Done():
				return
			}
		}
	}
}

// followRemote updates a URL-only source's checkout from its remote and
// requires HEAD to be the fetched tracking tip. pull --ff-only succeeds when
// HEAD is ahead of the remote (the remote rewound), so a successful update
// alone would leave the graph serving a commit the remote no longer has, with
// no error (#545 review round 1). The checkout is kept as it is either way,
// for the operator to recover.
func (h *Handler) followRemote(ctx context.Context, cfg handler.SourceConfig, repoPath string) error {
	if _, err := h.resolveRepoPath(ctx, cfg); err != nil {
		return err
	}
	head, err := headCommitSHA(ctx, repoPath)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "@{upstream}")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git rev-parse @{upstream}: %w", err)
	}
	if tip := strings.TrimSpace(string(out)); tip != head {
		return fmt.Errorf("git watch: checkout HEAD %s is not the remote tip %s: the remote rewound or diverged; remove the clone to follow it again",
			shortSHA(head), shortSHA(tip))
	}
	return nil
}

// followBranch keeps a remote multi-branch source's branch checkout at its
// remote tip, unless the checkout is the directory the source's parent clone
// updates: that clone is its only writer, so the branch only reads HEAD.
// fetched reports whether this tick fetched. The parent's directory is
// derived as EnsureRepo derives it and compared by identity on each tick, so
// a relative workspace, a symlink or another spelling of the same directory
// is shared, and a parent not cloned yet is not. Any other Stat error fails
// the poll rather than writing on a guess.
func (h *Handler) followBranch(ctx context.Context, cfg handler.SourceConfig, repoPath string) (fetched bool, err error) {
	shared, err := sharesParentCheckout(repoPath, h.cfg.WorkspaceDir, cfg.GetURL())
	if err != nil || shared {
		return false, err
	}
	opts := workspace.Options{Token: h.cfg.Token, TokenHosts: h.cfg.TokenHosts}
	if err := workspace.RefreshBranch(ctx, repoPath, cfg.GetBranch(), opts); err != nil {
		return false, err
	}
	return true, nil
}

// sharesParentCheckout reports whether repoPath is the directory a URL-only
// git source for repoURL clones into under workspaceDir.
func sharesParentCheckout(repoPath, workspaceDir, repoURL string) (bool, error) {
	if workspaceDir == "" {
		return false, nil // no parent clone can exist without a workspace
	}
	parent, err := os.Stat(filepath.Join(workspaceDir, workspace.URLToSlug(repoURL)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("git watch: cannot tell whether %s is the source's clone: %w", repoPath, err)
	}
	own, err := os.Stat(repoPath)
	if err != nil {
		return false, fmt.Errorf("git watch: %w", err)
	}
	return os.SameFile(own, parent), nil
}

// localCfg is a minimal SourceConfig used internally by pollLoop.
type localCfg struct{ path, url string }

func (c *localCfg) GetType() string             { return handler.SourceTypeGit }
func (c *localCfg) GetPath() string             { return c.path }
func (c *localCfg) GetPaths() []string          { return nil }
func (c *localCfg) GetURL() string              { return c.url }
func (c *localCfg) GetBranch() string           { return "" }
func (c *localCfg) IsWatchEnabled() bool        { return false }
func (c *localCfg) GetKeyframeMode() string     { return "" }
func (c *localCfg) GetKeyframeInterval() string { return "" }
func (c *localCfg) GetSceneThreshold() float64  { return 0 }

// resolveRepoPath returns the local filesystem path to the repository.
// When a local path is configured, it is returned directly.
// When only a URL is configured, EnsureRepo clones or pulls the repository
// into WorkspaceDir and returns the resulting path.
func (h *Handler) resolveRepoPath(ctx context.Context, cfg handler.SourceConfig) (string, error) {
	if p := cfg.GetPath(); p != "" {
		if err := workspace.RequireRepoRoot(ctx, p); err != nil {
			return "", err
		}
		h.probeSubmodules(ctx, p)
		return p, nil
	}
	repoURL := cfg.GetURL()
	if repoURL == "" {
		return "", fmt.Errorf("git handler: either path or url is required")
	}
	if h.cfg.WorkspaceDir == "" {
		return "", fmt.Errorf("git handler: workspace_dir required for remote repos (no local path set)")
	}
	opts := workspace.Options{Token: h.cfg.Token, TokenHosts: h.cfg.TokenHosts, SkipSubmodules: h.cfg.SkipSubmodules}
	path, err := workspace.EnsureRepo(ctx, repoURL, cfg.GetBranch(), h.cfg.WorkspaceDir, opts)
	if err != nil {
		return path, err
	}
	if err := workspace.RequireRepoRoot(ctx, path); err != nil {
		return "", err
	}
	h.probeSubmodules(ctx, path)
	return path, nil
}

// probeSubmodules refreshes the submodule inventory after every successful
// path resolution (initial and each poll). The inventory is the loudness
// source of truth: declared-but-unmaterialized trees surface on the status
// report instead of silently missing from the graph.
func (h *Handler) probeSubmodules(ctx context.Context, repoPath string) {
	inv, err := workspace.ListSubmodules(ctx, repoPath)
	if err != nil {
		if h.cfg.Logger != nil {
			h.cfg.Logger.Debug("submodule probe failed", "repo", repoPath, "error", err)
		}
		return
	}
	h.subMu.Lock()
	h.submodules = inv
	h.subMu.Unlock()
}

// SubmoduleInventory returns the latest submodule probe result, or nil before
// the first successful probe.
func (h *Handler) SubmoduleInventory() *workspace.SubmoduleInventory {
	h.subMu.RLock()
	defer h.subMu.RUnlock()
	return h.submodules
}

// systemSlug returns the system slug for entity ID construction.
// When a URL is configured, the slug is derived from the URL so that
// entity IDs remain stable across machines and clone locations.
// Falls back to the local path when no URL is available.
func (h *Handler) systemSlug(cfg handler.SourceConfig) string {
	return SystemSlug(cfg.GetURL(), cfg.GetPath(), h.cfg.BranchSlug)
}

// SystemSlug is the system every git entity of a repository is minted under:
// the URL's slug when a URL is set, else the repo directory's basename,
// branch-scoped by branchSlug. The shared-system guard (#354) calls it so the
// system it refuses on is the one ingest mints.
func SystemSlug(repoURL, repoPath, branchSlug string) string {
	slug := repoSlug(repoPath)
	if repoURL != "" {
		slug = workspace.URLToSlug(repoURL)
	}
	return entityid.BranchScopedSlug(slug, branchSlug)
}

// --------------------------------------------------------------------------
// Git primitives
// --------------------------------------------------------------------------

// headCommitSHA returns the full SHA of HEAD.
// headRef is a branch name and the commit that branch resolved to, read as
// one pair: Branch is "HEAD" and SHA is HEAD's commit when HEAD is detached.
type headRef struct{ Branch, SHA string }

// refOrHead returns ref, or the checkout's pair (readHeadRef) when ref is zero.
func refOrHead(ctx context.Context, repoPath string, ref headRef) (headRef, error) {
	if ref != (headRef{}) {
		return ref, nil
	}
	return readHeadRef(ctx, repoPath)
}

// headReadHook, when set by a test (export_test.go), runs between reading
// what HEAD holds and resolving its commit. Nil in production.
var headReadHook atomic.Pointer[func()]

func runHeadReadHook() {
	if hook := headReadHook.Load(); hook != nil {
		(*hook)()
	}
}

// readHeadRef returns the checkout's branch and commit from one coherent
// observation of HEAD (#567). It reads the HEAD file once: a detached HEAD
// names its commit there, so its pair needs no second read, and an attached
// HEAD names its branch, whose commit is resolved from the branch ref itself
// (resolveBranch). Reading what HEAD names with one git process and its commit
// with another could pair a detached HEAD with the commit of a branch the
// checkout reattached to in between (#558 review round 3). A HEAD the file
// cannot answer for (the reftable backend's stub, a symbolic link) is read
// through git instead (readHeadStable).
func readHeadRef(ctx context.Context, repoPath string) (headRef, error) {
	full, sha, ok, err := readHeadFile(ctx, repoPath)
	if err != nil {
		return headRef{}, err
	}
	if !ok {
		return readHeadStable(ctx, repoPath)
	}
	runHeadReadHook()
	if full == "" {
		return headRef{Branch: "HEAD", SHA: sha}, nil
	}
	return resolveBranch(ctx, repoPath, full)
}

// readHeadFile reads the checkout's HEAD file once and returns the full ref
// it names (attached) or the commit it holds (detached), parsed as git's
// files backend parses it: after "ref:" and leading ASCII whitespace, less
// trailing ASCII whitespace, so a branch name ending in a non-ASCII space
// keeps it (#558 round 3). ok is false when the file is not a plain HEAD the
// files backend wrote: the reftable stub refs/heads/.invalid, a symbolic link
// (core.preferSymlinkRefs), or content that is neither form.
func readHeadFile(ctx context.Context, repoPath string) (full, sha string, ok bool, err error) {
	path, err := gitOutput(ctx, repoPath, "rev-parse", "--git-path", "HEAD")
	if err != nil {
		return "", "", false, fmt.Errorf("git handler: get HEAD: %w", err)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(repoPath, path)
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return "", "", false, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", false, fmt.Errorf("git handler: get HEAD: %w", err)
	}
	const asciiSpace = " \t\n\v\f\r"
	content := strings.TrimRight(string(raw), asciiSpace)
	if rest, isRef := strings.CutPrefix(content, "ref:"); isRef {
		full = strings.TrimLeft(rest, asciiSpace)
		if full == "refs/heads/.invalid" {
			return "", "", false, nil
		}
		return full, "", true, nil
	}
	if isObjectID(content) {
		return "", content, true, nil
	}
	return "", "", false, nil
}

// isObjectID reports whether s is a full lowercase SHA-1 or SHA-256 object ID.
func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// resolveBranch returns full's branch name and the commit full resolves to,
// from the branch ref itself, not from HEAD, so a checkout that switches
// branch after HEAD was read still yields a name and a commit that belong
// together (#558 review round 2). full is used exactly as read, so it resolves
// to itself and not to a sibling; the name is full with its refs/heads/ prefix
// removed, never a second, possibly ambiguous lookup, and an empty name is
// refused (#558 round 3).
func resolveBranch(ctx context.Context, repoPath, full string) (headRef, error) {
	name := strings.TrimPrefix(full, "refs/heads/")
	if name == "" {
		return headRef{}, fmt.Errorf("git handler: get branch: HEAD names %q, which has no branch name", full)
	}
	sha, err := gitOutput(ctx, repoPath, "rev-parse", "--verify", "-q", full+"^{commit}")
	if err != nil {
		return headRef{}, fmt.Errorf("git handler: get HEAD: resolve %q: %w", full, err)
	}
	return headRef{Branch: name, SHA: sha}, nil
}

// headReadAttempts bounds how many times readHeadStable reads HEAD while
// looking for two consecutive reads that agree.
const headReadAttempts = 4

// readHeadStable reads HEAD through git, for a HEAD readHeadFile cannot
// answer for, and accepts a pair only when the next read returns the same pair.
//
// shortcut: two agreeing reads rule out one checkout transition during a read,
// not a timed sequence of transitions that recreates the first mixed pair
// (#870 review round 1); it applies only to reftable or symlinked HEADs. Read
// HEAD through a single git process if one ever exposes both forms at once.
func readHeadStable(ctx context.Context, repoPath string) (headRef, error) {
	prev, err := readHeadOnce(ctx, repoPath)
	if err != nil {
		return headRef{}, err
	}
	for range headReadAttempts - 1 {
		next, err := readHeadOnce(ctx, repoPath)
		if err != nil {
			return headRef{}, err
		}
		if next == prev {
			return next, nil
		}
		prev = next
	}
	return headRef{}, fmt.Errorf("git handler: get HEAD: the checkout changed during each of %d reads", headReadAttempts)
}

// readHeadOnce reads which ref HEAD names with git symbolic-ref, keeping its
// bytes as git printed them less the newline terminator, then resolves it
// (resolveBranch); a detached HEAD's commit comes from a second process.
func readHeadOnce(ctx context.Context, repoPath string) (headRef, error) {
	symref := exec.CommandContext(ctx, "git", "symbolic-ref", "-q", "HEAD")
	symref.Dir = repoPath
	out, err := symref.Output()
	runHeadReadHook()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return headRef{}, fmt.Errorf("git handler: get branch: git symbolic-ref HEAD: %w", err)
		}
		// Exit 1 with -q: HEAD is detached.
		sha, err := headCommitSHA(ctx, repoPath)
		if err != nil {
			return headRef{}, fmt.Errorf("git handler: get HEAD: %w", err)
		}
		return headRef{Branch: "HEAD", SHA: sha}, nil
	}
	return resolveBranch(ctx, repoPath, strings.TrimSuffix(string(out), "\n"))
}

// gitOutput runs git in repoPath and returns its trimmed standard output.
func gitOutput(ctx context.Context, repoPath string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func headCommitSHA(ctx context.Context, repoPath string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse HEAD: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// rootedHeadRef returns the checkout's branch and commit (readHeadRef) only
// while repoPath is still the top level of the repository git finds there:
// the poll reads HEAD before any re-ingest, so without the check it would read
// an enclosing repository once repoPath stopped being one (#507).
func rootedHeadRef(ctx context.Context, repoPath string) (headRef, error) {
	if err := workspace.RequireRepoRoot(ctx, repoPath); err != nil {
		return headRef{}, err
	}
	return readHeadRef(ctx, repoPath)
}

// commitRecord holds raw data parsed from git log output.
type commitRecord struct {
	sha         string
	authorName  string
	authorEmail string
	authorFull  string
	subject     string
	// files is the commit's complete changed-path set, or empty with
	// touchesOmitted naming why (touchedPaths).
	files          []string
	touchesOmitted string
}

// The bound on one commit's changed-path list (#523), on the raw path bytes
// git stores. The message carries about 259 bytes per touches triple plus the
// path as JSON, so plain paths under both bounds stay near 520 KiB.
//
// shortcut: bounds the raw path list only. JSON escaping can grow a path up to
// sixfold (\u0026 for &, \u00XX for a control byte; 1,000 paths of 200
// ampersands marshal to about 1.4 MB, reviewer's measure on #525), and a commit
// subject over about 500 KiB (sent as title and subject) is not bounded; such
// a commit can still exceed max_payload. Upgrade to a bound on the marshalled
// size if one is seen.
const (
	maxTouchedPaths     = 1000
	maxTouchedPathBytes = 262144
)

// touchedPaths returns the paths a commit entity carries: all of files, or
// none with the reason. A shallow boundary's parent is unknown, so git lists
// its whole tree; that reason wins over size. Every other commit, a genuine
// root included, keeps its set when within both bounds (equality included).
func touchedPaths(files []string, shallowBoundary bool) ([]string, string) {
	if shallowBoundary {
		return nil, source.TouchesOmittedShallowBoundary
	}
	if len(files) > maxTouchedPaths {
		return nil, source.TouchesOmittedOverLimit
	}
	n := 0
	for _, f := range files {
		n += len(f)
	}
	if n > maxTouchedPathBytes {
		return nil, source.TouchesOmittedOverLimit
	}
	return files, ""
}

// shallowFile returns the content of the repository's shallow file (the
// common directory's, from a linked worktree too); "" means not shallow.
func shallowFile(ctx context.Context, repoPath string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-path", "shallow")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse --git-path shallow: %w", err)
	}
	data, err := os.ReadFile(strings.TrimSuffix(string(out), "\n"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read shallow file: %w", err)
	}
	return string(data), nil
}

// listCommits walks the repo log and returns commit records, each with its
// bounded changed-path set. limit == 0 means return all commits.
//
// The shallow file is read once, and that snapshot is both handed to the walk
// (GIT_SHALLOW_FILE) and used to classify its commits, so a fetch that moves
// the boundary at any point cannot pair a whole-tree listing with another
// boundary state (#525 review rounds 1 and 2).
func listCommits(ctx context.Context, repoPath, rev string, limit int) ([]commitRecord, error) {
	snapshot, err := shallowFile(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	snap, err := os.CreateTemp("", "semsource-shallow-*")
	if err != nil {
		return nil, fmt.Errorf("shallow snapshot: %w", err)
	}
	defer os.Remove(snap.Name())
	_, werr := snap.WriteString(snapshot)
	if cerr := snap.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, fmt.Errorf("shallow snapshot: %w", werr)
	}

	// git runs in repoPath, so a name relative to SemSource's own working
	// directory (a relative TMPDIR) would not be found there.
	snapPath, err := filepath.Abs(snap.Name())
	if err != nil {
		return nil, fmt.Errorf("shallow snapshot: %w", err)
	}
	out, err := gitLog(ctx, repoPath, rev, limit, snapPath)
	if err != nil {
		return nil, err
	}
	records, err := parseGitLog(out)
	if err != nil {
		return nil, err
	}
	shallow := make(map[string]bool)
	for _, sha := range strings.Fields(snapshot) {
		shallow[sha] = true
	}
	for i := range records {
		records[i].files, records[i].touchesOmitted = touchedPaths(records[i].files, shallow[records[i].sha])
		for j, f := range records[i].files {
			records[i].files[j] = publishedPath(f)
		}
	}
	return records, nil
}

// publishedPath writes a path git stores as a touches object (design D5). A
// path that is valid UTF-8 with no '"', '\' or control byte is itself. Any
// other path takes git's C-quoted form: wrapped in '"', with \" \\ \a \b \t
// \n \v \f \r, and a three-digit octal escape for every other control byte
// and every byte outside a valid UTF-8 sequence. JSON carries only UTF-8, so
// raw invalid bytes would all become U+FFFD; every quoted form begins with '"'
// and no plain one does, so strconv.Unquote or git recovers the bytes.
func publishedPath(p string) string {
	if utf8.ValidString(p) && !strings.ContainsFunc(p, func(r rune) bool {
		return r < 0x20 || r == 0x7f || r == '"' || r == '\\'
	}) {
		return p
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(p); {
		c := p[i]
		if c >= utf8.RuneSelf {
			if r, size := utf8.DecodeRuneInString(p[i:]); r != utf8.RuneError || size > 1 {
				b.WriteString(p[i : i+size])
				i += size
				continue
			}
		}
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c >= 0x07 && c <= 0x0d:
			b.WriteByte('\\')
			b.WriteByte("abtnvfr"[c-0x07])
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
		i++
	}
	b.WriteByte('"')
	return b.String()
}

// gitLog runs the history walk with the shallow boundary read from
// shallowSnapshot (an empty file walks a full history). -z frames every field
// and path with NUL and writes paths raw (no core.quotePath quoting,
// whitespace kept); --raw gives each path a fixed-shape status token before
// it, so a path is never read as a header; --root, --no-renames,
// --ignore-submodules=none, --no-color and --no-show-signature make the
// listing independent of log.showRoot, diff.renames, diff.ignoreSubmodules,
// color and log.showSignature configuration.
func gitLog(ctx context.Context, repoPath, rev string, limit int, shallowSnapshot string) (string, error) {
	args := []string{
		"log", "-z", "--raw", "--no-abbrev", "--root", "--no-renames", "--ignore-submodules=none",
		"--no-color", "--no-show-signature", "--no-merges",
		"--format=" + logHeader + "%H%x00%aN%x00%aE%x00%s",
	}
	if limit > 0 {
		args = append(args, fmt.Sprintf("-n%d", limit))
	}
	// The walk starts at rev, a full SHA, never at implicit HEAD.
	args = append(args, rev, "--")
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoPath
	cmd.Env = append(os.Environ(), "GIT_SHALLOW_FILE="+shallowSnapshot)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git log: %w", err)
	}
	return string(out), nil
}

// logHeader opens each commit record in gitLog's output.
const logHeader = "COMMIT "

// parseGitLog reads gitLog's output: per commit four NUL-terminated header
// fields (logHeader+SHA, author name, author email, subject), then per
// changed path a raw status token (":<modes> <oids> <status>", the first one
// after a newline) and the path. --no-renames leaves no rename or copy, whose
// second path would make the parse fail. Anything else is an error rather
// than a guess.
func parseGitLog(output string) ([]commitRecord, error) {
	tokens := strings.Split(output, "\x00")
	var records []commitRecord
	i := 0
	for i < len(tokens) {
		if tokens[i] == "" && i == len(tokens)-1 {
			break
		}
		if !strings.HasPrefix(tokens[i], logHeader) || i+3 >= len(tokens) {
			return nil, fmt.Errorf("git log: unexpected record at field %d: %q", i, tokens[i])
		}
		rec := commitRecord{
			sha:         strings.TrimPrefix(tokens[i], logHeader),
			authorName:  tokens[i+1],
			authorEmail: tokens[i+2],
			subject:     tokens[i+3],
		}
		rec.authorFull = rec.authorName + " <" + rec.authorEmail + ">"
		i += 4
		// A status with no path after it falls out here and is refused as an
		// unexpected record.
		for i+1 < len(tokens) && isRawStatus(tokens[i]) {
			rec.files = append(rec.files, tokens[i+1])
			i += 2
		}
		records = append(records, rec)
	}
	return records, nil
}

// isRawStatus reports whether tok is a --raw status token. The first token
// of a commit's list follows a newline.
func isRawStatus(tok string) bool {
	tok = strings.TrimPrefix(tok, "\n")
	return strings.HasPrefix(tok, ":") && len(strings.Fields(tok)) == 5
}

// repoSlug converts a local repo path into a NATS-safe system slug.
// Uses the last path component (repo directory name) with slashes replaced.
func repoSlug(repoPath string) string {
	// Use the directory base name as the system slug.
	parts := strings.Split(strings.TrimRight(repoPath, "/"), "/")
	name := parts[len(parts)-1]
	if name == "" {
		return "unknown"
	}
	// Replace path-unsafe characters.
	name = strings.ReplaceAll(name, "/", "-")
	name = strings.ReplaceAll(name, ".", "-")
	return name
}

// shortSHA returns the first 7 characters of a SHA.
func shortSHA(sha string) string {
	if len(sha) >= 7 {
		return sha[:7]
	}
	return sha
}
