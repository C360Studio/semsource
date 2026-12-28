package sourcemanifest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"slices"
	"time"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/subwatch"
	"github.com/c360studio/semsource/workspace"
)

// DefaultDiscoveryInterval is how often the runtime discovery check runs for
// local sources when none of them sets branch_poll_interval.
const DefaultDiscoveryInterval = 15 * time.Second

// DefaultRemoteDiscoveryInterval is how often a remote multi-branch source is
// listed when it sets no branch_poll_interval: each listing reaches the
// remote (git ls-remote) for restart-only information (#303).
const DefaultRemoteDiscoveryInterval = 5 * time.Minute

// DiscoveryWatch is one discovering source the runtime check compares against
// what boot admitted (source-discovery spec, design D5).
type DiscoveryWatch struct {
	config.DiscoveryState
	RepoPath    string
	Patterns    []string // branch sources only
	MaxBranches int      // branch sources only; 0 = workspace.DefaultMaxBranches
	// Interval is the source's branch_poll_interval; 0 = unset.
	Interval time.Duration
	// URL is set for a remote multi-branch source: its branches are listed
	// from the remote, on its own schedule (#303).
	URL string
	// Partial is set when boot kept this parent's previously admitted
	// components without listing them (a missing checkout or a skipped
	// branch): Admitted is then not the whole admitted set, so there is
	// nothing exact to compare and nothing is reported pending, unless the
	// path is confirmed refused: the known admissions are then removals.
	Partial bool
	// Removed is the submodule paths (Admitted's keys) whose every
	// component kind a runtime removal disabled, held ones included: a
	// restart starts and stops nothing for them, so nothing is reported
	// pending for them (design D3 of submodule-removal-follows-pin).
	Removed map[string]bool
}

// discoveryInterval is how often the runtime check lists local watches: the
// shortest interval a watch sets, else DefaultDiscoveryInterval. Callers pass
// the local watches alone; a remote watch keeps its own interval
// (watchInterval).
func discoveryInterval(watches []DiscoveryWatch) time.Duration {
	var interval time.Duration
	for _, w := range watches {
		if w.Interval > 0 && (interval == 0 || w.Interval < interval) {
			interval = w.Interval
		}
	}
	if interval == 0 {
		return DefaultDiscoveryInterval
	}
	return interval
}

// watchInterval is each watch's period: the local group's shared
// discoveryInterval for a watch without a URL, and for a remote watch its
// own branch_poll_interval, else DefaultRemoteDiscoveryInterval.
func watchInterval(watches []DiscoveryWatch) []time.Duration {
	local := discoveryInterval(slices.DeleteFunc(slices.Clone(watches), func(w DiscoveryWatch) bool { return w.URL != "" }))
	out := make([]time.Duration, len(watches))
	for i, w := range watches {
		switch {
		case w.URL == "":
			out[i] = local
		case w.Interval > 0:
			out[i] = w.Interval
		default:
			out[i] = DefaultRemoteDiscoveryInterval
		}
	}
	return out
}

// discoverySchedule holds each watch's next deadline. Every watch is due at
// the start; after a check a watch's deadline advances by whole periods past
// now, so a watch is never checked before its deadline and a late wake does
// not run it twice.
type discoverySchedule struct {
	every []time.Duration
	next  []time.Time
}

func newDiscoverySchedule(watches []DiscoveryWatch, start time.Time) *discoverySchedule {
	s := &discoverySchedule{every: watchInterval(watches), next: make([]time.Time, len(watches))}
	for i := range s.next {
		s.next[i] = start
	}
	return s
}

// due returns the watches whose deadline is at or before now and advances
// their deadlines.
func (s *discoverySchedule) due(now time.Time) []int {
	var out []int
	for i, at := range s.next {
		if at.After(now) {
			continue
		}
		out = append(out, i)
		for !s.next[i].After(now) {
			s.next[i] = s.next[i].Add(s.every[i])
		}
	}
	return out
}

// earliest is the next deadline of any watch.
func (s *discoverySchedule) earliest() time.Time {
	first := s.next[0]
	for _, at := range s.next[1:] {
		if at.Before(first) {
			first = at
		}
	}
	return first
}

// DiscoveryStatus is the discovery block on /source-manifest/status and
// source_status: what a restart would change, per discovering source.
type DiscoveryStatus struct {
	RestartRequired bool                    `json:"restart_required"`
	Sources         []DiscoverySourceStatus `json:"sources"`
}

// DiscoverySourceStatus is one discovering source's current state and the
// changes a restart would make to its branches or submodules.
type DiscoverySourceStatus struct {
	Source      string            `json:"source"`
	Kind        string            `json:"kind"` // "branch" or "submodule"
	State       string            `json:"state"`
	Error       string            `json:"error,omitempty"`
	NotAdmitted int               `json:"not_admitted,omitempty"`
	Pending     []DiscoveryChange `json:"pending,omitempty"`
}

// DiscoveryChange is one branch or submodule a restart would add, remove, or
// (for a moved submodule pin) change.
type DiscoveryChange struct {
	Kind   string `json:"kind"`   // "branch" or "submodule"
	Name   string `json:"name"`   // branch name or submodule path
	Change string `json:"change"` // "added", "removed", or "changed"
}

// checkDiscovery compares what each watch's boot admitted with what a restart
// would find now. It only lists refs and submodule pins: it creates no
// worktree and writes no configuration. A listing failure reports
// listing_failed without restart_required (owner ruling Q2); a confirmed
// refusal reports what boot admitted as pending removals.
func checkDiscovery(ctx context.Context, watches []DiscoveryWatch) *DiscoveryStatus {
	results := make([]DiscoverySourceStatus, len(watches))
	for i, w := range watches {
		results[i] = checkWatch(ctx, w)
	}
	return discoveryStatus(results)
}

// discoveryStatus assembles the block from each watch's latest result:
// restart_required is set when any source has a pending change.
func discoveryStatus(results []DiscoverySourceStatus) *DiscoveryStatus {
	out := &DiscoveryStatus{Sources: append([]DiscoverySourceStatus{}, results...)}
	for _, src := range results {
		out.RestartRequired = out.RestartRequired || len(src.Pending) > 0
	}
	return out
}

// checkWatch is one watch's current state and pending changes.
func checkWatch(ctx context.Context, w DiscoveryWatch) DiscoverySourceStatus {
	src := DiscoverySourceStatus{Source: w.Source, Kind: w.Kind, State: config.DiscoveryOK}
	if w.State == config.DiscoveryListingFailed {
		// Boot kept this parent's names without knowing them, so there is
		// no boot set to compare: report the boot failure, never a pending
		// list or restart_required (owner ruling Q2).
		src.State, src.Error = w.State, w.Error
		return src
	}
	_, statErr := os.Stat(w.RepoPath)
	missing := errors.Is(statErr, fs.ErrNotExist)
	var now map[string]string
	var err error
	if !missing {
		now, src.NotAdmitted, err = listNow(ctx, w)
	}
	// A confirmed refusal outranks the partial fallback: the next boot
	// retires the known admissions whatever else boot kept.
	if w.Partial && !errors.Is(err, workspace.ErrNotRepoRoot) {
		src.State, src.Error, src.NotAdmitted = w.State, "boot kept components it could not list; a restart rediscovers this source", 0
		return src
	}
	if missing {
		src.State = config.DiscoveryAwaitingCheckout
		return src
	}
	if src.NotAdmitted > 0 {
		src.State = config.DiscoveryCapped
	}
	if err != nil && !errors.Is(err, workspace.ErrNotRepoRoot) {
		src.State, src.Error, src.NotAdmitted = config.DiscoveryListingFailed, err.Error(), 0
		return src
	}
	if err != nil {
		// Confirmed refused: the next boot retires everything boot
		// admitted for this parent, so each is a pending removal.
		src.State, src.Error, src.NotAdmitted, now = config.DiscoveryRefused, err.Error(), 0, nil
	}
	src.Pending = slices.DeleteFunc(diffAdmitted(w.Kind, w.Admitted, now), func(c DiscoveryChange) bool { return w.Removed[c.Name] })
	// Boot admitted this parent but named branches it could not check out
	// or could not refresh to their remote tip; keep saying so until a
	// restart. Only an ok or capped boot's error is that kind.
	if src.Error == "" && (w.State == config.DiscoveryOK || w.State == config.DiscoveryCapped) {
		src.Error = w.Error
	}
	return src
}

// listNow is what a restart would find for w now: submodule pins, or the
// branch set and how many matches the cap leaves out.
func listNow(ctx context.Context, w DiscoveryWatch) (map[string]string, int, error) {
	if w.Kind == "submodule" {
		now, err := subwatch.Pins(ctx, w.RepoPath)
		return now, 0, err
	}
	return restartBranches(ctx, w)
}

// restartBranches is the branch set the next boot would admit: the matching
// local branches up to the cap, in listing order, as boot's expansion takes
// them, and how many matches the cap leaves out.
//
// shortcut: externally created worktrees boot also admits are not counted,
// so they can show as pending removals, and a skipped branch whose cause was
// fixed is not reported; upgrade if an operator relies on either.
func restartBranches(ctx context.Context, w DiscoveryWatch) (map[string]string, int, error) {
	branches, err := currentBranches(ctx, w)
	if err != nil {
		return nil, 0, err
	}
	// A branch boot could not create a worktree for takes no slot, as at
	// boot, and is not pending: a restart does not admit it either.
	matched := slices.DeleteFunc(workspace.MatchBranches(branches, w.Patterns), func(b string) bool {
		return slices.Contains(w.Skipped, b)
	})
	limit := w.MaxBranches
	if limit <= 0 {
		limit = workspace.DefaultMaxBranches
	}
	notAdmitted := 0
	if len(matched) > limit {
		notAdmitted = len(matched) - limit
		matched = matched[:limit]
	}
	out := make(map[string]string, len(matched))
	for _, b := range matched {
		out[b] = ""
	}
	return out, notAdmitted, nil
}

// currentBranches lists w's branches as boot would: local refs for a local
// source; for a remote one, the remote's branches once the checkout is
// confirmed to be a repository's top level. Read-only: nothing is fetched
// and origin is neither read nor changed (boot alone reconciles it).
func currentBranches(ctx context.Context, w DiscoveryWatch) ([]string, error) {
	if w.URL == "" {
		return workspace.ListBranches(ctx, w.RepoPath)
	}
	if err := workspace.RequireRepoRoot(ctx, w.RepoPath); err != nil {
		return nil, err
	}
	return workspace.ListRemoteBranches(ctx, w.URL, workspace.Options{Token: config.GitToken(), TokenHosts: config.GitTokenHosts()})
}

// diffAdmitted lists, sorted by name, what differs between the boot set and
// the current one: names only now are added, names only at boot are removed,
// and names whose value (a submodule's gitlink SHA) moved are changed.
func diffAdmitted(kind string, boot, now map[string]string) []DiscoveryChange {
	var out []DiscoveryChange
	for name, v := range now {
		was, ok := boot[name]
		switch {
		case !ok:
			out = append(out, DiscoveryChange{Kind: kind, Name: name, Change: "added"})
		case was != v:
			out = append(out, DiscoveryChange{Kind: kind, Name: name, Change: "changed"})
		}
	}
	for name := range boot {
		if _, ok := now[name]; !ok {
			out = append(out, DiscoveryChange{Kind: kind, Name: name, Change: "removed"})
		}
	}
	slices.SortFunc(out, func(a, b DiscoveryChange) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out
}

// startDiscoveryCheck runs the read-only check for every watch now, then
// wakes at the earliest deadline and checks only the watches that are due
// (local watches at their shared discoveryInterval, each remote at its own
// interval), keeping every other watch's last result in the served status.
func (c *Component) startDiscoveryCheck(ctx context.Context, watches []DiscoveryWatch) context.CancelFunc {
	checkCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	if len(watches) == 0 {
		return cancel
	}
	c.workers.Go(func() {
		sched := newDiscoverySchedule(watches, time.Now())
		results := make([]DiscoverySourceStatus, len(watches))
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-checkCtx.Done():
				return
			case <-timer.C:
			}
			for _, i := range sched.due(time.Now()) {
				results[i] = checkWatch(checkCtx, watches[i])
			}
			status := discoveryStatus(results)
			c.statusMu.Lock()
			c.discovery = status
			c.statusMu.Unlock()
			c.refreshStatus()
			timer.Reset(time.Until(sched.earliest()))
		}
	})
	return cancel
}
