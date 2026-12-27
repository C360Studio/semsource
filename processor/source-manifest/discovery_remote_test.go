package sourcemanifest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// checkTimes runs the schedule from start through end and returns, per
// watch, the minutes (as offsets from start) at which it was checked after
// the initial check every watch gets at start.
func checkTimes(watches []DiscoveryWatch, end time.Duration) [][]time.Duration {
	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	sched := newDiscoverySchedule(watches, start)
	out := make([][]time.Duration, len(watches))
	if got := sched.due(start); len(got) != len(watches) {
		panic("not every watch was due at the start")
	}
	for {
		at := sched.earliest()
		if at.Sub(start) > end {
			return out
		}
		for _, i := range sched.due(at) {
			out[i] = append(out[i], at.Sub(start))
		}
	}
}

func minutes(ms ...int) []time.Duration {
	out := make([]time.Duration, len(ms))
	for i, m := range ms {
		out[i] = time.Duration(m) * time.Minute
	}
	return out
}

// TestDiscoverySchedule: each remote watch is checked at its own deadlines
// (five minutes when unset), not at another watch's shorter interval; the
// local watches keep their shared interval (the shortest one a local watch
// sets), so a local-only pair of unset and 1m still runs every minute. A
// shortest-interval ticker would check the 5m remote at 4 and 6, never 5.
//
// spec: source-discovery / The runtime check lists a remote multi-branch source from the remote at its own interval
// spec: source-discovery / Runtime discovery is read-only and reports what a restart would change
func TestDiscoverySchedule(t *testing.T) {
	remote := func(d time.Duration) DiscoveryWatch { return DiscoveryWatch{URL: "https://example.com/r", Interval: d} }

	got := checkTimes([]DiscoveryWatch{remote(2 * time.Minute), remote(0)}, 10*time.Minute)
	if want := [][]time.Duration{minutes(2, 4, 6, 8, 10), minutes(5, 10)}; !reflect.DeepEqual(got, want) {
		t.Errorf("2m and unset remotes checked at %v; want %v", got, want)
	}

	got = checkTimes([]DiscoveryWatch{{}, {Interval: time.Minute}}, 3*time.Minute)
	if want := [][]time.Duration{minutes(1, 2, 3), minutes(1, 2, 3)}; !reflect.DeepEqual(got, want) {
		t.Errorf("local unset + 1m checked at %v; want every minute for both", got)
	}

	got = checkTimes([]DiscoveryWatch{{Interval: 15 * time.Second}, remote(0)}, 10*time.Minute)
	if len(got[0]) != 40 || !reflect.DeepEqual(got[1], minutes(5, 10)) {
		t.Errorf("local 15s ran %d times, remote at %v; want 40 and [5m 10m]", len(got[0]), got[1])
	}

	// A remote's own interval does not set the local group's: an unset local
	// beside a 2m remote stays at the 15 s default.
	got = checkTimes([]DiscoveryWatch{{}, remote(2 * time.Minute)}, 2*time.Minute)
	if len(got[0]) != 8 || !reflect.DeepEqual(got[1], minutes(2)) {
		t.Errorf("local unset ran %d times, 2m remote at %v; want 8 and [2m]", len(got[0]), got[1])
	}

	// A late wake runs an overdue watch once and keeps its cadence.
	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	sched := newDiscoverySchedule([]DiscoveryWatch{remote(2 * time.Minute)}, start)
	sched.due(start)
	if due := sched.due(start.Add(5 * time.Minute)); len(due) != 1 {
		t.Fatalf("due at 5m = %v; want the overdue watch once", due)
	}
	if next := sched.earliest().Sub(start); next != 6*time.Minute {
		t.Errorf("next deadline after a late wake = %s; want 6m", next)
	}
}

// remoteCheckout serves a repository with main and feature/b and returns its
// URL, its upstream path and a depth-1 checkout of it.
func remoteCheckout(t *testing.T) (string, string, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	upstream := filepath.Join(served, "acme", "widgets")
	testutil.InitGitRepo(t, upstream, "main")
	testutil.Git(t, upstream, "branch", "feature/b")
	url := testutil.ServeGitRepos(t, served) + "/acme/widgets"
	checkout, err := workspace.EnsureRepo(context.Background(), url, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return url, upstream, checkout
}

func remoteWatch(url, checkout string, admitted ...string) DiscoveryWatch {
	w := DiscoveryWatch{URL: url, RepoPath: checkout, Patterns: []string{"feature/*"}}
	w.Source, w.Kind, w.State = url, "branch", config.DiscoveryOK
	w.Admitted = map[string]string{}
	for _, b := range admitted {
		w.Admitted[b] = ""
	}
	return w
}

// TestCheckDiscovery_RemoteBranchesFromTheRemote: a branch created on the
// remote (feature/b, never fetched) is pending added, and an admitted branch
// deleted there (feature/a, still a local branch) pending removed; the check
// fetches nothing and leaves the checkout's refs and origin as they were.
//
// spec: source-discovery / The runtime check lists a remote multi-branch source from the remote at its own interval
func TestCheckDiscovery_RemoteBranchesFromTheRemote(t *testing.T) {
	url, _, checkout := remoteCheckout(t)
	testutil.Git(t, checkout, "branch", "feature/a")
	refs := testutil.Git(t, checkout, "for-each-ref")
	tree := treeOf(t, checkout)

	got := checkDiscovery(context.Background(), []DiscoveryWatch{remoteWatch(url, checkout, "feature/a")})
	want := []DiscoveryChange{
		{Kind: "branch", Name: "feature/a", Change: "removed"},
		{Kind: "branch", Name: "feature/b", Change: "added"},
	}
	if !got.RestartRequired || got.Sources[0].State != config.DiscoveryOK || !reflect.DeepEqual(got.Sources[0].Pending, want) {
		t.Fatalf("check = %+v; want ok, restart_required, pending %v", got, want)
	}
	if after := testutil.Git(t, checkout, "for-each-ref"); after != refs {
		t.Errorf("refs changed:\n%s\nwant:\n%s", after, refs)
	}
	if after := treeOf(t, checkout); !slices.Equal(after, tree) {
		t.Errorf("checkout tree changed: %v; want %v", after, tree)
	}
}

// TestCheckDiscovery_RemoteRootAndReachability: a remote watch whose checkout
// path is a plain directory inside another repository is refused, so what
// boot admitted is pending removal, without the remote being listed; a
// remote that cannot be reached is listing_failed with no pending entry.
//
// spec: source-discovery / The runtime check lists a remote multi-branch source from the remote at its own interval
// spec: source-discovery / A confirmed refusal retires the refused parent's sole components
func TestCheckDiscovery_RemoteRootAndReachability(t *testing.T) {
	url, _, checkout := remoteCheckout(t)
	nested := filepath.Join(checkout, "plain")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got := checkDiscovery(context.Background(), []DiscoveryWatch{remoteWatch(url, nested, "feature/a")})
	if s := got.Sources[0]; s.State != config.DiscoveryRefused || !reflect.DeepEqual(s.Pending,
		[]DiscoveryChange{{Kind: "branch", Name: "feature/a", Change: "removed"}}) {
		t.Errorf("nested path: %+v; want refused with feature/a pending removal", s)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	got = checkDiscovery(context.Background(), []DiscoveryWatch{remoteWatch(gone.URL+"/acme/widgets", checkout, "feature/a")})
	if s := got.Sources[0]; s.State != config.DiscoveryListingFailed || s.Error == "" || len(s.Pending) != 0 || got.RestartRequired {
		t.Errorf("unreachable remote: %+v; want listing_failed with the error and nothing pending", s)
	}
}
