package sourcemanifest

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/subwatch"
)

func discoveryGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e.com", "GIT_ALLOW_PROTOCOL=file")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func discoveryRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	discoveryGit(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	discoveryGit(t, dir, "add", ".")
	discoveryGit(t, dir, "commit", "-m", "init")
	return dir
}

func (s *DiscoveryStatus) pending(name, change string) bool {
	for _, src := range s.Sources {
		for _, p := range src.Pending {
			if p.Name == name && p.Change == change {
				return true
			}
		}
	}
	return false
}

// treeOf lists every path under root, so a test can assert a check left the
// filesystem as it found it.
func treeOf(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(root, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out = append(out, p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func branchWatch(repo string, admitted ...string) DiscoveryWatch {
	set := map[string]string{}
	for _, b := range admitted {
		set[b] = ""
	}
	return DiscoveryWatch{
		DiscoveryState: config.DiscoveryState{Source: repo, Kind: "branch", State: config.DiscoveryOK, Admitted: set},
		RepoPath:       repo, Patterns: []string{"feature/*"},
	}
}

// TestCheckDiscovery pins task 4.1: the check reports what a restart would add
// or retire against the boot set, types each failure (D4), never sets
// restart_required for a listing failure (Q2), and touches nothing on disk.
//
// A branch boot kept admitted but could not refresh stays named in the error
// with nothing pending (#909), while a boot refusal's error is not carried
// once the listing succeeds.
//
// spec: openspec/specs/source-discovery/spec.md#Requirement: Runtime discovery is read-only and reports what a restart would change
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestCheckDiscovery(t *testing.T) {
	repo := discoveryRepo(t)
	discoveryGit(t, repo, "branch", "feature/a")
	discoveryGit(t, repo, "branch", "feature/b")
	parent := filepath.Dir(repo)
	before := treeOf(t, parent)
	ctx := context.Background()

	t.Run("pending against the boot set", func(t *testing.T) {
		got := checkDiscovery(ctx, []DiscoveryWatch{branchWatch(repo, "feature/a", "feature/gone")})
		want := []DiscoveryChange{
			{Kind: "branch", Name: "feature/b", Change: "added"},
			{Kind: "branch", Name: "feature/gone", Change: "removed"},
		}
		if !got.RestartRequired || !reflect.DeepEqual(got.Sources[0].Pending, want) {
			t.Fatalf("got %+v; want restart_required with %+v", got, want)
		}
	})
	t.Run("nothing pending", func(t *testing.T) {
		got := checkDiscovery(ctx, []DiscoveryWatch{branchWatch(repo, "feature/a", "feature/b")})
		if got.RestartRequired || len(got.Sources[0].Pending) != 0 || got.Sources[0].State != config.DiscoveryOK {
			t.Fatalf("got %+v; want ok with nothing pending", got)
		}
	})
	t.Run("capped", func(t *testing.T) {
		w := branchWatch(repo, "feature/a")
		w.MaxBranches = 1
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		src := got.Sources[0]
		if src.State != config.DiscoveryCapped || src.NotAdmitted != 1 || got.RestartRequired {
			t.Fatalf("got %+v; want capped, one not admitted, nothing pending", got)
		}
	})
	t.Run("awaiting checkout", func(t *testing.T) {
		got := checkDiscovery(ctx, []DiscoveryWatch{branchWatch(filepath.Join(parent, "absent"))})
		if got.Sources[0].State != config.DiscoveryAwaitingCheckout || got.RestartRequired {
			t.Fatalf("got %+v; want awaiting_checkout", got)
		}
	})
	t.Run("checkout arrived after an awaiting boot", func(t *testing.T) {
		w := branchWatch(repo)
		w.State = config.DiscoveryAwaitingCheckout
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		if !got.RestartRequired || !got.pending("feature/a", "added") || got.Sources[0].State != config.DiscoveryOK {
			t.Fatalf("got %+v; want the matching branches pending once the checkout exists", got)
		}
		w.Patterns = []string{"release/*"}
		if got := checkDiscovery(ctx, []DiscoveryWatch{w}); got.RestartRequired {
			t.Fatalf("got %+v; want no restart when nothing matches (the clone component stays)", got)
		}
	})
	t.Run("a branch boot could not check out is not pending", func(t *testing.T) {
		w := branchWatch(repo, "feature/b")
		w.MaxBranches, w.Skipped, w.Error = 1, []string{"feature/a"}, "could not be checked out: feature/a"
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		src := got.Sources[0]
		if got.RestartRequired || len(src.Pending) != 0 || src.State != config.DiscoveryOK || src.Error != w.Error {
			t.Fatalf("got %+v; want feature/b still admitted, nothing pending, and the boot error shown", got)
		}
	})
	t.Run("a branch boot could not refresh stays named", func(t *testing.T) {
		w := branchWatch(repo, "feature/a", "feature/b")
		w.Error = "could not be refreshed: feature/b"
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		src := got.Sources[0]
		if got.RestartRequired || len(src.Pending) != 0 || src.State != config.DiscoveryOK || src.Error != w.Error {
			t.Fatalf("got %+v; want both admitted, nothing pending, and the refresh error shown", got)
		}
		w.State, w.Error = config.DiscoveryRefused, "boot refused this path"
		if got := checkDiscovery(ctx, []DiscoveryWatch{w}); got.Sources[0].Error != "" {
			t.Fatalf("got %+v; want a boot refusal's error dropped once the listing succeeds", got)
		}
	})
	t.Run("submodule parent whose checkout arrived with no pins", func(t *testing.T) {
		w := DiscoveryWatch{RepoPath: repo, DiscoveryState: config.DiscoveryState{
			Source: repo, Kind: "submodule", State: config.DiscoveryAwaitingCheckout,
		}}
		if got := checkDiscovery(ctx, []DiscoveryWatch{w}); got.RestartRequired {
			t.Fatalf("got %+v; want no restart for a checkout without submodules", got)
		}
	})
	t.Run("boot listing failure reports state only", func(t *testing.T) {
		w := branchWatch(repo)
		w.State, w.Error, w.Admitted = config.DiscoveryListingFailed, "boot: for-each-ref failed", nil
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		src := got.Sources[0]
		if got.RestartRequired || len(src.Pending) != 0 || src.State != config.DiscoveryListingFailed || src.Error != w.Error {
			t.Fatalf("got %+v; want the boot failure with nothing pending", got)
		}
	})
	t.Run("partial boot set reports nothing pending", func(t *testing.T) {
		w := branchWatch(repo)
		w.State, w.Partial = config.DiscoveryAwaitingCheckout, true
		got := checkDiscovery(ctx, []DiscoveryWatch{w})
		if got.RestartRequired || len(got.Sources[0].Pending) != 0 || got.Sources[0].Error == "" {
			t.Fatalf("got %+v; want no pending entries and the reason shown", got)
		}
	})
	t.Run("listing failure does not require a restart", func(t *testing.T) {
		got := checkDiscovery(ctx, []DiscoveryWatch{branchWatch(t.TempDir(), "feature/a")})
		src := got.Sources[0]
		if src.State != config.DiscoveryListingFailed || src.Error == "" || got.RestartRequired || len(src.Pending) != 0 {
			t.Fatalf("got %+v; want listing_failed with an error and restart_required false", got)
		}
	})

	if after := treeOf(t, parent); !reflect.DeepEqual(before, after) {
		t.Fatalf("the check changed the filesystem:\nbefore %v\nafter  %v", before, after)
	}
	if wt := discoveryGit(t, repo, "worktree", "list", "--porcelain"); strings.Count(wt, "worktree ") != 1 {
		t.Fatalf("the check created a worktree:\n%s", wt)
	}
}

// TestCheckDiscovery_Submodules pins the submodule side: a pin added, moved,
// or removed since boot is pending as added, changed, or removed, and so is
// a URL-only move (a fork at the same commit), which changes the project
// the submodule's components carry.
func TestCheckDiscovery_Submodules(t *testing.T) {
	sub := discoveryRepo(t)
	parent := discoveryRepo(t)
	discoveryGit(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", sub, "libs/sub")
	discoveryGit(t, parent, "commit", "-m", "add submodule")
	boot, err := subwatch.Pins(context.Background(), parent)
	if err != nil || len(boot) != 1 {
		t.Fatalf("boot pins = %v, %v", boot, err)
	}

	w := DiscoveryWatch{RepoPath: parent, DiscoveryState: config.DiscoveryState{
		Source: parent, Kind: "submodule", State: config.DiscoveryOK,
		Admitted: map[string]string{"libs/sub": "0000000000000000 other", "libs/gone": boot["libs/sub"]},
	}}
	got := checkDiscovery(context.Background(), []DiscoveryWatch{w})
	want := []DiscoveryChange{
		{Kind: "submodule", Name: "libs/gone", Change: "removed"},
		{Kind: "submodule", Name: "libs/sub", Change: "changed"},
	}
	if !got.RestartRequired || !reflect.DeepEqual(got.Sources[0].Pending, want) {
		t.Fatalf("got %+v; want %+v", got, want)
	}

	w.Admitted = boot
	if got := checkDiscovery(context.Background(), []DiscoveryWatch{w}); got.RestartRequired {
		t.Fatalf("got %+v; want nothing pending at the boot pin", got)
	}

	fork := filepath.Join(filepath.Dir(sub), "fork")
	discoveryGit(t, filepath.Dir(sub), "clone", "-q", sub, fork)
	discoveryGit(t, parent, "config", "--file", ".gitmodules", "submodule.libs/sub.url", fork)
	got = checkDiscovery(context.Background(), []DiscoveryWatch{w})
	if !got.RestartRequired || !reflect.DeepEqual(got.Sources[0].Pending, []DiscoveryChange{{Kind: "submodule", Name: "libs/sub", Change: "changed"}}) {
		t.Fatalf("URL-only move: got %+v; want libs/sub pending as changed", got)
	}
}

// TestCheckDiscovery_FullyRemovedSubmodule: a submodule path boot marked
// fully removed (every kind disabled by runtime removals) is reported
// pending for no change, since a restart starts and stops nothing for it,
// while each other path keeps its report.
//
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestCheckDiscovery_FullyRemovedSubmodule(t *testing.T) {
	sub := discoveryRepo(t)
	parent := discoveryRepo(t)
	discoveryGit(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", sub, "libs/sub")
	discoveryGit(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", sub, "libs/kept")
	discoveryGit(t, parent, "commit", "-m", "add submodules")
	boot, err := subwatch.Pins(context.Background(), parent)
	if err != nil || len(boot) != 2 {
		t.Fatalf("boot pins = %v, %v", boot, err)
	}
	moved := "0000000000000000 other"
	for _, tc := range []struct {
		name     string
		admitted map[string]string
		removed  map[string]bool
		want     []DiscoveryChange
	}{
		{"moved pin of a fully removed path", map[string]string{"libs/sub": moved, "libs/kept": boot["libs/kept"]},
			map[string]bool{"libs/sub": true}, nil},
		{"populated while running", map[string]string{"libs/kept": boot["libs/kept"]},
			map[string]bool{"libs/sub": true}, nil},
		{"link gone", map[string]string{"libs/sub": boot["libs/sub"], "libs/kept": boot["libs/kept"], "libs/gone": moved},
			map[string]bool{"libs/gone": true}, nil},
		{"each path judged alone", map[string]string{"libs/sub": moved, "libs/kept": moved},
			map[string]bool{"libs/sub": true}, []DiscoveryChange{{Kind: "submodule", Name: "libs/kept", Change: "changed"}}},
		{"a partly removed path still reports", map[string]string{"libs/sub": moved, "libs/kept": boot["libs/kept"]},
			nil, []DiscoveryChange{{Kind: "submodule", Name: "libs/sub", Change: "changed"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := DiscoveryWatch{RepoPath: parent, Removed: tc.removed, DiscoveryState: config.DiscoveryState{
				Source: parent, Kind: "submodule", State: config.DiscoveryOK, Admitted: tc.admitted,
			}}
			got := checkDiscovery(context.Background(), []DiscoveryWatch{w})
			pending := got.Sources[0].Pending
			if len(pending) == 0 {
				pending = nil
			}
			if got.RestartRequired != (tc.want != nil) || !reflect.DeepEqual(pending, tc.want) {
				t.Fatalf("got restart=%v pending=%+v; want %+v", got.RestartRequired, got.Sources[0].Pending, tc.want)
			}
		})
	}
}

// TestDiscoveryStatusBlock pins task 4.2: the running check's result is the
// discovery block on the served status (which /source-manifest/status and
// source_status both return), and the block is absent when no source
// discovers. The check holds no configuration store, so it cannot write one;
// TestCheckDiscovery proves it leaves the filesystem and worktrees alone.
//
// spec: openspec/specs/source-discovery/spec.md#Requirement: Runtime discovery is read-only and reports what a restart would change
func TestDiscoveryStatusBlock(t *testing.T) {
	repo := discoveryRepo(t)
	discoveryGit(t, repo, "branch", "feature/a")
	stored := make(chan struct{}, 8)
	c := &Component{
		logger:     slog.Default(),
		aggregator: newStatusAggregator(0),
		statusBuilt: func() {
			select {
			case stored <- struct{}{}:
			default:
			}
		},
	}
	c.config.Namespace = "acme"

	c.refreshStatus()
	<-stored
	var bare map[string]json.RawMessage
	if err := json.Unmarshal(c.statusData, &bare); err != nil {
		t.Fatal(err)
	}
	if _, ok := bare["discovery"]; ok {
		t.Fatalf("discovery present with no discovering source: %s", c.statusData)
	}

	cancel := c.startDiscoveryCheck(context.Background(), []DiscoveryWatch{branchWatch(repo)})
	<-stored
	cancel()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err := c.workers.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	var got struct {
		Discovery struct {
			RestartRequired bool `json:"restart_required"`
			Sources         []struct {
				Source  string `json:"source"`
				Kind    string `json:"kind"`
				State   string `json:"state"`
				Pending []struct {
					Kind, Name, Change string
				} `json:"pending"`
			} `json:"sources"`
		} `json:"discovery"`
	}
	c.statusMu.RLock()
	data := c.statusData
	c.statusMu.RUnlock()
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	d := got.Discovery
	if !d.RestartRequired || len(d.Sources) != 1 || d.Sources[0].Source != repo || d.Sources[0].Kind != "branch" ||
		d.Sources[0].State != "ok" || len(d.Sources[0].Pending) != 1 ||
		d.Sources[0].Pending[0].Name != "feature/a" || d.Sources[0].Pending[0].Change != "added" {
		t.Fatalf("discovery block = %s", data)
	}
}

func TestDiscoveryInterval(t *testing.T) {
	for _, tc := range []struct {
		watches []DiscoveryWatch
		want    time.Duration
	}{
		{nil, DefaultDiscoveryInterval},
		{[]DiscoveryWatch{{}, {Interval: 0}}, DefaultDiscoveryInterval},
		{[]DiscoveryWatch{{Interval: 60 * time.Second}, {}}, 60 * time.Second},
		{[]DiscoveryWatch{{Interval: 60 * time.Second}, {Interval: 2 * time.Second}}, 2 * time.Second},
	} {
		if got := discoveryInterval(tc.watches); got != tc.want {
			t.Errorf("discoveryInterval(%+v) = %s; want %s", tc.watches, got, tc.want)
		}
	}
}

// TestCheckDiscovery_RefusedWhileRunning: a parent boot admitted branches for
// stops being a repository's top level (its .git is removed, so git finds the
// enclosing repository). The read-only check reports refused, each admitted
// branch as a pending removal and restart_required; a parent with nothing
// admitted reports refused alone (#507 review round 2).
//
// spec: source-discovery / A confirmed refusal retires the refused parent's sole components
func TestCheckDiscovery_RefusedWhileRunning(t *testing.T) {
	outer := discoveryRepo(t)
	inner := filepath.Join(outer, "inner")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	discoveryGit(t, inner, "init", "-b", "main")
	discoveryGit(t, inner, "commit", "--allow-empty", "-m", "c")
	discoveryGit(t, inner, "branch", "feature/a")
	if err := os.RemoveAll(filepath.Join(inner, ".git")); err != nil {
		t.Fatal(err)
	}
	before := treeOf(t, outer)

	got := checkDiscovery(context.Background(), []DiscoveryWatch{branchWatch(inner, "feature/a")})
	src := got.Sources[0]
	want := []DiscoveryChange{{Kind: "branch", Name: "feature/a", Change: "removed"}}
	if src.State != config.DiscoveryRefused || !strings.Contains(src.Error, "is not a repository's top level") ||
		!got.RestartRequired || !reflect.DeepEqual(src.Pending, want) {
		t.Errorf("got %+v; want refused, restart_required, pending %+v", got, want)
	}

	got = checkDiscovery(context.Background(), []DiscoveryWatch{branchWatch(inner)})
	if src := got.Sources[0]; src.State != config.DiscoveryRefused || got.RestartRequired || len(src.Pending) != 0 {
		t.Errorf("got %+v; want refused with nothing pending and no restart_required", got)
	}

	// Boot skipped feature/a, admitted feature/b and kept a prior child
	// (Partial). A confirmed mismatch outranks the partial fallback either
	// way: the known admission is the removal a restart makes.
	for _, partial := range []bool{true, false} {
		w := branchWatch(inner, "feature/b")
		w.Skipped, w.Error, w.Partial = []string{"feature/a"}, "worktree for feature/a: exit status 128", partial
		got := checkDiscovery(context.Background(), []DiscoveryWatch{w})
		want := []DiscoveryChange{{Kind: "branch", Name: "feature/b", Change: "removed"}}
		if src := got.Sources[0]; src.State != config.DiscoveryRefused || !got.RestartRequired || !reflect.DeepEqual(src.Pending, want) {
			t.Errorf("partial=%v: got %+v; want refused, restart_required, pending %+v", partial, got, want)
		}
	}
	// An unconfirmed lookup (no repository here at all) keeps the partial
	// fallback: nothing pending, no restart.
	w := branchWatch(t.TempDir(), "feature/b")
	w.Skipped, w.Partial = []string{"feature/a"}, true
	got = checkDiscovery(context.Background(), []DiscoveryWatch{w})
	if src := got.Sources[0]; src.State != config.DiscoveryOK || got.RestartRequired || len(src.Pending) != 0 ||
		!strings.Contains(src.Error, "boot kept components it could not list") {
		t.Errorf("unconfirmed partial: got %+v; want the partial fallback", got)
	}

	if after := treeOf(t, outer); !reflect.DeepEqual(after, before) {
		t.Errorf("the check changed the filesystem: %d paths before, %d after", len(before), len(after))
	}
}
