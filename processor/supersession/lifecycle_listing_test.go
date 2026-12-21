package supersession

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// listingRig runs a lifecycle queue over w on the test's own goroutine, so
// requests arrive exactly where a test sends them: before the run, from
// w.beforeList, or from after, which runs when a pass finishes.
type listingRig struct {
	t     *testing.T
	c     *Component
	w     *linkWorld
	after func(pass int)
	errs  []error
	// kept records, after each pass, whether a listing is held.
	kept []bool
}

func newListingRig(t *testing.T, w *linkWorld, mut lifecycleMutator) *listingRig {
	t.Helper()
	r := &listingRig{t: t, w: w}
	r.c = &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: w}, mutClient: mut,
		entityHead: func(context.Context) (uint64, error) {
			w.headReads++
			if w.headReads == w.headFailOn {
				return 0, errHeadRead
			}
			if w.staleHeads > 0 {
				w.staleHeads--
				return w.head, nil
			}
			return w.rev, nil
		},
		indexRetryWait: time.Millisecond,
	}
	return r
}

func (r *listingRig) send(reqs ...graph.LifecycleRunRequest) {
	r.t.Helper()
	for _, req := range reqs {
		if resp, err := send(r.t, r.c, req); err != nil || !resp.Accepted {
			r.t.Fatalf("send %+v: resp=%+v err=%v", req, resp, err)
		}
	}
}

// drain runs the worker until no request waits.
func (r *listingRig) drain() {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.c.onLifecyclePass = func(_ graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		r.errs = append(r.errs, err)
		r.kept = append(r.kept, r.c.shared != nil)
		if r.after != nil {
			r.after(len(r.errs))
		}
	}
	r.c.onLifecycleSettled = func(graph.LifecycleRunRequest) {
		if r.c.lifecycle.size() == 0 {
			cancel()
		}
	}
	r.c.runLifecycleQueue(ctx)
}

// want checks how many passes ran, none failing, and how many listings.
func (r *listingRig) want(passes, listings int) {
	r.t.Helper()
	if err := errors.Join(r.errs...); err != nil {
		r.t.Errorf("a pass failed: %v", err)
	}
	if len(r.errs) != passes || r.w.listings != listings {
		r.t.Errorf("%d passes from %d listings, want %d from %d", len(r.errs), r.w.listings, passes, listings)
	}
}

func (r *listingRig) reason(id string) string { return staleReason(r.w.entities[id].Triples) }

// repo is one repository on disk holding files; its owner is its system.
func repo(t *testing.T, system string, files ...string) graph.LifecycleRunRequest {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return graph.LifecycleRunRequest{Org: "acme", Systems: []string{system}, Owner: system, RootPath: root,
		Reason: graph.LifecycleReasonPathMissing}
}

func owned(e gtypes.EntityState, owner string) gtypes.EntityState {
	e.Triples = replacePredicate(e.Triples, source.EntityLifecycleOwner,
		[]message.Triple{{Subject: e.ID, Predicate: source.EntityLifecycleOwner, Object: owner}})
	return e
}

func fileID(system, file string) string { return "acme.semsource." + system + ".golang.file." + file }

// fileIn is a code file entity of system at file.go, marked with marker.
func fileIn(system, file, marker string) gtypes.EntityState {
	return owned(codeNode(fileID(system, file), semsourceast.TypeFile, file+".go", "", marker), system)
}

// bothWays runs check over requests that wait together, which take shared
// listings, and over the same requests each run alone, which take one each.
func bothWays(t *testing.T, world func() *linkWorld, reqs []graph.LifecycleRunRequest, shared int, check func(*testing.T, *listingRig)) {
	t.Helper()
	t.Run("waiting together", func(t *testing.T) {
		w := world()
		r := newListingRig(t, w, w)
		r.send(reqs...)
		r.drain()
		r.want(len(reqs), shared)
		check(t, r)
	})
	t.Run("each alone", func(t *testing.T) {
		w := world()
		r := newListingRig(t, w, w)
		for _, req := range reqs {
			r.send(req)
			r.drain()
		}
		r.want(len(reqs), len(reqs))
		check(t, r)
	})
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestWaitingRepositoriesShareOneListing(t *testing.T) {
	reqs := []graph.LifecycleRunRequest{repo(t, "a", "back.go", "live.go"), repo(t, "b", "live.go"), repo(t, "c", "back.go")}
	world := func() *linkWorld {
		return newLinkWorld(
			fileIn("a", "gone", ""), fileIn("a", "back", "path_missing"), fileIn("a", "live", ""),
			fileIn("b", "live", ""),
			fileIn("c", "gone", "file_deleted"), fileIn("c", "back", "path_missing"), fileIn("c", "lost", ""))
	}
	want := map[string]string{
		fileID("a", "gone"): "path_missing", fileID("a", "back"): "", fileID("a", "live"): "",
		fileID("b", "live"): "",
		fileID("c", "gone"): "file_deleted", fileID("c", "back"): "", fileID("c", "lost"): "path_missing",
	}
	bothWays(t, world, reqs, 1, func(t *testing.T, r *listingRig) {
		for id, reason := range want {
			if got := r.reason(id); got != reason {
				t.Errorf("%s is marked %q, want %q", id, got, reason)
			}
		}
	})
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestARequestAfterTheListingBeganListsAgain(t *testing.T) {
	a, b, c, d := repo(t, "a"), repo(t, "b"), repo(t, "c"), repo(t, "d")
	w := newLinkWorld(fileIn("a", "gone", ""), fileIn("d", "gone", ""))
	r := newListingRig(t, w, w)
	arrived := false
	w.beforeList = func(context.Context) error {
		if !arrived {
			arrived = true
			r.send(b) // the first listing has begun
		}
		return nil
	}
	r.after = func(pass int) {
		if pass == 1 {
			// The changes b and c are about land after that listing.
			w.put(fileIn("b", "new", ""))
			w.put(fileIn("c", "new", ""))
			r.send(c)
		}
	}
	r.send(a, d)
	r.drain()
	// a lists and d shares; b lists again and c shares that.
	r.want(4, 2)
	for _, id := range []string{fileID("a", "gone"), fileID("b", "new"), fileID("c", "new"), fileID("d", "gone")} {
		if r.reason(id) != "path_missing" {
			t.Errorf("%s is unmarked, want path_missing", id)
		}
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestAMergeAfterTheListingBeganListsAgain(t *testing.T) {
	deleted := func(req graph.LifecycleRunRequest, path string) graph.LifecycleRunRequest {
		req.Reason, req.Deleted = graph.LifecycleReasonFileDeleted, []string{path}
		return req
	}
	base := repo(t, "b")
	for name, tt := range map[string]struct {
		waiting, later graph.LifecycleRunRequest
		want           string
	}{
		"identical":       {base, base, "path_missing"},
		"adjacent delete": {deleted(base, "gone.go"), deleted(base, "new.go"), "file_deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newLinkWorld(fileIn("a", "gone", ""), fileIn("b", "gone", ""))
			r := newListingRig(t, w, w)
			r.after = func(pass int) {
				if pass == 1 {
					w.put(fileIn("b", "new", ""))
					r.send(tt.later)
				}
			}
			r.send(repo(t, "a"), tt.waiting)
			r.drain()
			r.want(2, 2)
			if got := r.reason(fileID("b", "new")); got != tt.want {
				t.Errorf("the file the merged request is about is marked %q, want %q", got, tt.want)
			}
		})
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestALaterPassSeesEarlierMarkers(t *testing.T) {
	disk := repo(t, "a", "back.go")
	named := disk
	named.Reason, named.Deleted = graph.LifecycleReasonFileDeleted, []string{"gone.go"}
	absent := func(paths ...string) graph.LifecycleRunRequest {
		return graph.LifecycleRunRequest{Org: "acme", Systems: []string{"a"}, Owner: "a",
			Reason: graph.LifecycleReasonFileDeleted, Absent: paths}
	}
	fileDeleted := disk
	fileDeleted.Reason = graph.LifecycleReasonFileDeleted
	for _, tt := range []struct {
		name       string
		reqs       []graph.LifecycleRunRequest
		gone, back string // the markers at the end
		writes     int
	}{
		// The second pass would mark gone.go and clear back.go again.
		{"a write is not repeated", []graph.LifecycleRunRequest{disk, fileDeleted}, "path_missing", "", 2},
		// Only a marker whose reason is path_missing becomes file_deleted.
		{"the reason is seen", []graph.LifecycleRunRequest{disk, named}, "file_deleted", "", 3},
		// back.go starts marked: cleared, marked; gone.go marked, cleared.
		{"absent sets keep their order", []graph.LifecycleRunRequest{absent("gone.go"), absent("back.go")}, "", "file_deleted", 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			world := func() *linkWorld { return newLinkWorld(fileIn("a", "gone", ""), fileIn("a", "back", "path_missing")) }
			bothWays(t, world, tt.reqs, 1, func(t *testing.T, r *listingRig) {
				if gone, back := r.reason(fileID("a", "gone")), r.reason(fileID("a", "back")); gone != tt.gone || back != tt.back {
					t.Errorf("gone.go %q and back.go %q, want %q and %q", gone, back, tt.gone, tt.back)
				}
				if n := int(r.w.rev) - 2; n != tt.writes {
					t.Errorf("%d writes, want %d", n, tt.writes)
				}
			})
		})
	}
}

// refusingWorld refuses its refuse-th write (1 is the first) with err.
type refusingWorld struct {
	*linkWorld
	refuse, writes int
	err            error
}

func (w *refusingWorld) Reconcile(ctx context.Context, m projection.ReconcileMutation) (projection.MutationReceipt, error) {
	if w.writes++; w.writes == w.refuse {
		return projection.MutationReceipt{}, w.err
	}
	return w.linkWorld.Reconcile(ctx, m)
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestAFailureIsNeverShared(t *testing.T) {
	mismatch := &projection.MutationError{Kind: projection.MutationRevisionConflict, Code: gtypes.ErrorCodeRevisionMismatch,
		Commit: projection.CommitNotCommitted, Err: errors.New("revision mismatch")}
	down := errors.New("store down")
	for _, tt := range []struct {
		name     string
		refuse   int // which write, one per repository
		refusal  error
		failList int
		listings int // answered
		failed   []bool
	}{
		// b shares the listing of a's re-run, never the refused attempt's.
		{"a re-run lists again", 1, mismatch, 0, 2, []bool{false, false, false}},
		{"a re-run after a kept listing lists again", 2, mismatch, 0, 2, []bool{false, false, false}},
		{"a pass that fails on a kept listing drops it", 2, down, 0, 2, []bool{false, true, false}},
		{"a failed pass leaves none", 1, down, 0, 2, []bool{true, false, false}},
		{"a failed listing is not used", 0, nil, 1, 1, []bool{true, false, false}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newLinkWorld(fileIn("a", "gone", ""), fileIn("b", "gone", ""), fileIn("c", "gone", ""))
			lists := 0
			w.beforeList = func(context.Context) error {
				if lists++; lists == tt.failList {
					return down
				}
				return nil
			}
			r := newListingRig(t, w, &refusingWorld{linkWorld: w, refuse: tt.refuse, err: tt.refusal})
			r.send(repo(t, "a"), repo(t, "b"), repo(t, "c"))
			r.drain()
			var failed []bool
			for _, err := range r.errs {
				failed = append(failed, err != nil)
			}
			if !slices.Equal(failed, tt.failed) || w.listings != tt.listings {
				t.Errorf("failed %v from %d listings, want %v from %d", failed, w.listings, tt.failed, tt.listings)
			}
			for i, system := range []string{"a", "b", "c"} {
				if marked := r.reason(fileID(system, "gone")) != ""; marked == tt.failed[i] {
					t.Errorf("%s/gone.go marked = %v after a pass that failed = %v", system, marked, tt.failed[i])
				}
			}
		})
	}
}

// A pass that links nothing needs no head, so it succeeds without one; b's
// pass, which marks code, needs the head its own listing reads.
// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestAListingWithoutItsHeadIsNotShared(t *testing.T) {
	w := newLinkWorld(fileIn("b", "gone", ""))
	w.headFailOn = 1
	r := newListingRig(t, w, w)
	r.send(repo(t, "a"), repo(t, "b"))
	r.drain()
	r.want(2, 2)
}

// A pass that writes a marker reads the head again before linking. When that
// read fails and no link needed it, the pass still succeeds, but its listing is
// dropped (review round 1 on PR #820). The marked entity is a document: marking
// code makes the linker need the head.
// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestAFailedHeadRefreshDropsTheListing(t *testing.T) {
	const doc = "acme.semsource.a.web.doc.guide"
	for _, tt := range []struct {
		name         string
		files        []string // in a
		before, want string   // the document's marker
	}{
		{"a clear", []string{"guide.md"}, "path_missing", ""},
		{"a mark", nil, "", "path_missing"},
	} {
		for _, reused := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, listing reused %v", tt.name, reused), func(t *testing.T) {
				w := newLinkWorld(owned(replayEntity(doc, tt.before), "a"))
				w.headFailOn = 2 // the refresh; 1 is the listing's own
				r := newListingRig(t, w, w)
				kept := []bool{false, false}
				if reused {
					r.send(repo(t, "idle")) // makes the listing a reuses
					kept = []bool{true, false, false}
				}
				r.send(repo(t, "a", tt.files...), repo(t, "b"))
				r.drain()
				r.want(len(kept), 2)
				if !slices.Equal(r.kept, kept) {
					t.Errorf("a listing is held after each pass: %v, want %v", r.kept, kept)
				}
				if got := r.reason(doc); got != tt.want {
					t.Errorf("the document is marked %q, want %q", got, tt.want)
				}
			})
		}
	}
}

const (
	sharedFn      = sysSvc + "golang.function.a-go-Start"
	sharedPassage = sysDocs + "web.chunk.p"
)

// linkedRoots are a docs root whose passage mentions Start and a code root
// that held it in a.go, with their requests in that order.
func linkedRoots(t *testing.T, codeFiles ...string) (docs, code graph.LifecycleRunRequest, passage, start gtypes.EntityState) {
	t.Helper()
	docs, code = repo(t, "docs"), repo(t, "svc", codeFiles...)
	if err := os.MkdirAll(filepath.Join(docs.RootPath, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs.RootPath, "docs", "guide.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return docs, code, owned(passageWith(sharedPassage, "Start"), "docs"), owned(fn(sharedFn, "Start", "a.go", "svc"), "svc")
}

// The linker skips a passage whose listed links are the ones it wants, so a
// listing that missed the docs pass's link write would hide it from the code
// pass (judge's ruling on PR #820).
// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestALaterPassSeesEarlierLinks(t *testing.T) {
	t.Run("a link to code the next pass marks is removed", func(t *testing.T) {
		docs, code, passage, start := linkedRoots(t)
		bothWays(t, func() *linkWorld { return newLinkWorld(passage, start) }, []graph.LifecycleRunRequest{docs, code}, 1,
			func(t *testing.T, r *listingRig) {
				if got := r.w.links(sharedPassage); got != nil || r.reason(sharedFn) != "path_missing" {
					t.Errorf("links %v with Start marked %q, want none and path_missing", got, r.reason(sharedFn))
				}
				if n := len(r.w.linkWrites); n != 2 {
					t.Errorf("%d link writes, want the docs pass's and the code pass's", n)
				}
			})
	})
	t.Run("a removed link comes back with its code", func(t *testing.T) {
		docs, code, passage, start := linkedRoots(t, "a.go")
		start.Triples = append(start.Triples, staleTriple(sharedFn, graph.LifecycleReasonPathMissing))
		passage.Triples = append(passage.Triples, ref(source.DocLinkMentions, sharedFn))
		bothWays(t, func() *linkWorld { return newLinkWorld(passage, start) }, []graph.LifecycleRunRequest{docs, code}, 1,
			func(t *testing.T, r *listingRig) {
				if got := r.w.links(sharedPassage); !slices.Equal(got, []string{sharedFn}) || r.reason(sharedFn) != "" {
					t.Errorf("links %v with Start marked %q, want Start, unmarked", got, r.reason(sharedFn))
				}
			})
	})
	t.Run("a passage newer than the head lists again", func(t *testing.T) {
		docs, code, passage, start := linkedRoots(t)
		w := newLinkWorld(passage, start)
		r := newListingRig(t, w, w)
		r.after = func(pass int) {
			if pass == 1 {
				w.head, w.staleHeads = 2, 1 // the head before the docs pass's link write
			}
		}
		r.send(docs, code)
		r.drain()
		r.want(2, 2)
		if got := w.links(sharedPassage); got != nil {
			t.Errorf("links %v, want none", got)
		}
	})
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestALinksOnlyPassEndsSharing(t *testing.T) {
	w := newLinkWorld(fileIn("a", "live", ""))
	r := newListingRig(t, w, w)
	r.send(repo(t, "a", "live.go"), repo(t, "b"), graph.LinksOnlyRequest("acme"), repo(t, "c"), repo(t, "d"))
	heads := []int{}
	r.after = func(int) { heads = append(heads, w.headReads) }
	r.drain()
	// a and b share one, the links-only pass makes its own, c and d share one.
	r.want(5, 3)
	if want := []int{1, 1, 3, 4, 4}; !slices.Equal(heads, want) {
		t.Errorf("head reads after each pass %v, want %v: the links-only pass reads it twice", heads, want)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestAListingIsHeldOnlyWhileARequestCanUseIt(t *testing.T) {
	w := newLinkWorld(fileIn("a", "gone", ""))
	r := newListingRig(t, w, w)
	var log bytes.Buffer
	r.c.logger = slog.New(slog.NewTextHandler(&log, nil))
	r.send(repo(t, "a"), repo(t, "b"), graph.LinksOnlyRequest("acme"))
	r.drain()
	if want := []bool{true, false, false}; !slices.Equal(r.kept, want) {
		t.Errorf("a listing is held after each pass: %v, want %v", r.kept, want)
	}
	// The log tells an operator which pass listed.
	var reused []string
	for _, line := range strings.Split(log.String(), "\n") {
		if _, v, ok := strings.Cut(line, "listing_reused="); ok {
			reused = append(reused, v)
		}
	}
	if want := []string{"false", "true"}; !slices.Equal(reused, want) {
		t.Errorf("listing_reused logged as %v, want %v", reused, want)
	}
}

// randomHistory is a small graph of two code systems and a docs system, with
// markers and links set at random, and two to five requests over them.
func randomHistory(seed uint64) (states []gtypes.EntityState, reqs []graph.LifecycleRunRequest) {
	systems := []string{"svc", "other", "docs"}
	rng := rand.New(rand.NewPCG(seed, 733))
	pick := func(n int) bool { return rng.IntN(n) == 0 }
	for _, system := range systems[:2] {
		for _, name := range []string{"Run", "Stop"} {
			e := owned(fn("acme.semsource."+system+".golang.function."+name, name, name+".go", system), system)
			if pick(3) {
				e.Triples = append(e.Triples, staleTriple(e.ID, graph.LifecycleReasonPathMissing))
			}
			states = append(states, e)
		}
	}
	for i, mentions := range [][]string{{"Run"}, {"Stop"}, {"Run", "Stop"}} {
		p := owned(passageWith(fmt.Sprintf("acme.semsource.docs.web.chunk.p%d", i), mentions...), "docs")
		if pick(2) {
			p.Triples = append(p.Triples, ref(source.DocLinkMentions, states[rng.IntN(4)].ID))
		}
		states = append(states, p)
	}
	for range 2 + rng.IntN(4) {
		system := systems[rng.IntN(3)]
		absent := []string{}
		for _, path := range []string{"Run.go", "Stop.go", "docs/guide.md"} {
			if pick(2) {
				absent = append(absent, path)
			}
		}
		reqs = append(reqs, graph.LifecycleRunRequest{Org: "acme", Systems: []string{system}, Owner: system,
			Reason: graph.LifecycleReasonFileDeleted, Absent: absent})
	}
	return states, reqs
}

// Any run of waiting requests leaves the markers and links the same requests
// leave when each lists for itself. The reference is the separate-listing
// path, which the tests above pin with literals.
// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestSharedListingsMatchSeparateOnes(t *testing.T) {
	relinked := 0
	for seed := range uint64(400) {
		states, reqs := randomHistory(seed)
		outcome := func(together bool) (map[string]string, *listingRig) {
			w := newLinkWorld(states...)
			r := newListingRig(t, w, w)
			for _, req := range reqs {
				r.send(req)
				if !together {
					r.drain()
				}
			}
			if together {
				r.drain()
			}
			if err := errors.Join(r.errs...); err != nil {
				t.Fatalf("seed %d, together %v: %v", seed, together, err)
			}
			got := map[string]string{}
			for id := range w.entities {
				got[id] = fmt.Sprint(r.reason(id), w.links(id))
			}
			return got, r
		}
		want, alone := outcome(false)
		got, together := outcome(true)
		for id := range want {
			if got[id] != want[id] {
				t.Errorf("seed %d, requests %+v: %s ends %s, want %s", seed, reqs, id, got[id], want[id])
			}
		}
		if alone.w.listings != len(reqs) || together.w.listings >= len(reqs) {
			t.Errorf("seed %d: %d listings together and %d alone for %d requests", seed, together.w.listings, alone.w.listings, len(reqs))
		}
		relinked += len(together.w.linkWrites)
	}
	if relinked == 0 {
		t.Error("no history wrote a link")
	}
}
