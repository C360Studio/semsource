package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// relinkFixture is frozen AST sources over one peer registry, each publishing
// through a recording client the test reads.
type relinkFixture struct {
	t   *testing.T
	reg *peerRegistry
	ctx context.Context
}

func newRelinkFixture(t *testing.T) *relinkFixture {
	return &relinkFixture{t: t, reg: newPeerRegistry(), ctx: testCtx(t)}
}

// component is a frozen source (no watch, no index_interval) over paths whose
// publications land in the returned client.
func (f *relinkFixture) component(paths ...*pathWatcher) (*Component, *recordingClient) {
	f.t.Helper()
	client := &recordingClient{}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	pub, err := entitypub.New(client, logger)
	if err != nil {
		f.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pub.Start(ctx)
	f.t.Cleanup(func() { _ = pub.Stop(context.Background()); cancel() })
	c := &Component{
		authority: peerAuth, logger: logger, bodyStore: newFakeStore(), publisher: pub,
		distinct: entitypub.NewDistinctTracker(), fileHashes: make(map[string]string),
		watchers: paths, peers: f.reg,
	}
	for _, pw := range paths {
		c.admitLookups(pw, pw.parsers["go"])
	}
	if !c.frozen() {
		f.t.Fatal("fixture: the component is not frozen")
	}
	return c, client
}

// finishSeed does what runSeed does after a frozen source's last path, and
// waits for any re-link it started.
func (f *relinkFixture) finishSeed(c *Component) {
	f.t.Helper()
	c.relinkCtx = f.ctx
	c.seedDone.Store(true)
	c.relinkMissedPeers()
	f.wait(c)
}

func (f *relinkFixture) wait(c *Component) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.workers.Wait(ctx); err != nil {
		f.t.Fatalf("re-link worker not joined: %v", err)
	}
	if err := c.publisher.WaitSettled(ctx); err != nil {
		f.t.Fatal(err)
	}
}

// countWalks counts each full walk of pw by its first file.
func countWalks(pw *pathWatcher, first string) *atomic.Int32 {
	var n atomic.Int32
	pw.walkFileDone = func(path string) {
		if filepath.Base(path) == first {
			n.Add(1)
		}
	}
	return &n
}

// published reports whether client carries a calls statement from caller to
// target.
func published(t *testing.T, client *recordingClient, caller, target string) bool {
	t.Helper()
	client.mu.Lock()
	defer client.mu.Unlock()
	for _, m := range client.msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatal(err)
		}
		found := false
		walkTriples(v, func(s, p string, o any) {
			if s == caller && p == semsourceast.CodeCalls && o == target {
				found = true
			}
		})
		if found {
			return true
		}
	}
	return false
}

// lastCalls is the calls objects of caller in the last message client
// carries for it.
func lastCalls(t *testing.T, client *recordingClient, caller string) []any {
	t.Helper()
	client.mu.Lock()
	defer client.mu.Unlock()
	var last []any
	for _, m := range client.msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatal(err)
		}
		var calls []any
		seen := false
		walkTriples(v, func(s, p string, o any) {
			if s == caller {
				seen = true
				if p == semsourceast.CodeCalls {
					calls = append(calls, o)
				}
			}
		})
		if seen {
			last = calls
		}
	}
	return last
}

func msgCount(client *recordingClient) int {
	client.mu.Lock()
	defer client.mu.Unlock()
	return len(client.msgs)
}

// TestFrozenPathRelinksAfterPeerView: separate frozen sources and sibling
// paths of one frozen source, whose caller's read missed the engine's first
// view, link the caller once the seed is over; when the engine installs first,
// the caller links on its seed and walks once.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestFrozenPathRelinksAfterPeerView(t *testing.T) {
	target := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
	caller := subscribeVerbID(peerAuth)

	t.Run("separate sources, caller first", func(t *testing.T) {
		f := newRelinkFixture(t)
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ca, appClient := f.component(app)
		ce, _ := f.component(eng)
		walks := countWalks(app, "component.go")
		seed(t, ca, app)
		seed(t, ce, eng)
		f.finishSeed(ce)
		f.wait(ca)
		if published(t, appClient, caller, target) {
			t.Fatal("fixture: the caller linked on its seed")
		}
		f.finishSeed(ca)
		if !published(t, appClient, caller, target) {
			t.Fatalf("after the re-link the caller still has no edge to %s", target)
		}
		if got := lastCalls(t, appClient, caller); !slices.Contains(got, any(target)) {
			t.Fatalf("the caller's latest publication calls %v, want %s", got, target)
		}
		if n := walks.Load(); n != 2 {
			t.Fatalf("caller walks = %d, want 2 (seed and one re-link)", n)
		}
	})

	t.Run("a qualified function's external target is replaced", func(t *testing.T) {
		f := newRelinkFixture(t)
		appDir, engDir := t.TempDir(), t.TempDir()
		writeFiles(t, appDir, map[string]string{"go.mod": "module example.org/app\n",
			"use/use.go": "package use\n\nimport \"example.org/engine/natsclient\"\n\nfunc Use() { natsclient.New() }\n"})
		writeFiles(t, engDir, map[string]string{"go.mod": "module example.org/engine\n",
			"natsclient/new.go": "package natsclient\n\ntype Client struct{}\n\nfunc New() *Client { return nil }\n"})
		app := newPeerPath(t, peerAuth, "app", appDir)
		eng := newPeerPath(t, peerAuth, "engine", engDir)
		ca, appClient := f.component(app)
		ce, _ := f.component(eng)
		use := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "Use", "use/use.go").ID
		newID := semsourceast.NewCodeEntity(peerAuth, "golang", "engine", semsourceast.TypeFunction, "New", "natsclient/new.go").ID
		const ext = "external:example.org/engine/natsclient.New"
		seed(t, ca, app)
		seed(t, ce, eng)
		f.finishSeed(ce)
		f.wait(ca) // the seed's publications have reached the client
		if got := lastCalls(t, appClient, use); !slices.Equal(got, []any{ext}) {
			t.Fatalf("fixture: the seeded caller calls %v, want [%s]", got, ext)
		}
		f.finishSeed(ca)
		if got := lastCalls(t, appClient, use); !slices.Equal(got, []any{newID}) {
			t.Fatalf("after the re-link the caller calls %v, want [%s]", got, newID)
		}
	})

	t.Run("a nested module's caller re-links", func(t *testing.T) {
		// A peer lookup reads the nested module's go.mod, which a seed with no
		// peer never needed; the seed must have read it too, or an unchanged
		// checkout refuses (as semteams and semengine did live on #660).
		f := newRelinkFixture(t)
		appDir, engDir := t.TempDir(), t.TempDir()
		writeFiles(t, appDir, map[string]string{"go.mod": "module example.org/app\n",
			"tools/go.mod":     "module example.org/tools\n",
			"tools/use/use.go": "package use\n\nimport \"example.org/engine/natsclient\"\n\nfunc Use() { natsclient.New() }\n"})
		writeFiles(t, engDir, map[string]string{"go.mod": "module example.org/engine\n",
			"natsclient/new.go": "package natsclient\n\ntype Client struct{}\n\nfunc New() *Client { return nil }\n"})
		app := newPeerPath(t, peerAuth, "app", appDir)
		eng := newPeerPath(t, peerAuth, "engine", engDir)
		ca, appClient := f.component(app)
		ce, _ := f.component(eng)
		use := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "Use", "tools/use/use.go").ID
		newID := semsourceast.NewCodeEntity(peerAuth, "golang", "engine", semsourceast.TypeFunction, "New", "natsclient/new.go").ID
		seed(t, ca, app)
		seed(t, ce, eng)
		f.finishSeed(ce)
		f.finishSeed(ca)
		if got := lastCalls(t, appClient, use); !slices.Equal(got, []any{newID}) {
			t.Fatalf("after the re-link the nested caller calls %v, want [%s]", got, newID)
		}
	})

	t.Run("separate sources, engine first", func(t *testing.T) {
		f := newRelinkFixture(t)
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ca, appClient := f.component(app)
		ce, _ := f.component(eng)
		walks := countWalks(app, "component.go")
		seed(t, ce, eng)
		seed(t, ca, app)
		f.finishSeed(ce)
		f.finishSeed(ca)
		if !published(t, appClient, caller, target) || walks.Load() != 1 {
			t.Fatalf("linked %v after %d walks, want linked on the one seed walk",
				published(t, appClient, caller, target), walks.Load())
		}
	})

	t.Run("sibling paths of one source", func(t *testing.T) {
		f := newRelinkFixture(t)
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		c, client := f.component(app, eng)
		walks := countWalks(app, "component.go")
		seed(t, c, app)
		seed(t, c, eng)
		f.finishSeed(c)
		if !published(t, client, caller, target) || walks.Load() != 2 {
			t.Fatalf("linked %v after %d caller walks, want linked after 2",
				published(t, client, caller, target), walks.Load())
		}
	})

	for _, siblings := range []bool{false, true} {
		t.Run(fmt.Sprintf("overlapping walks, siblings %v", siblings), func(t *testing.T) {
			overlapping(t, siblings, caller, target)
		})
	}
}

// overlapping runs the engine's and the caller's walks so both read the
// registry before either view installs, as separate sources or as sibling
// paths of one source, and checks the caller links once the seeds are over.
func overlapping(t *testing.T, siblings bool, caller, target string) {
	f := newRelinkFixture(t)
	app := newPeerPath(t, peerAuth, "app", appRoot(t))
	eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
	var ca, ce *Component
	var appClient *recordingClient
	if siblings {
		ca, appClient = f.component(app, eng)
		ce = ca
	} else {
		ca, appClient = f.component(app)
		ce, _ = f.component(eng)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	eng.walkFileDone = func(string) {
		select {
		case <-started:
		default:
			close(started)
			<-release
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := ce.seedPath(f.ctx, eng)
		done <- err
	}()
	<-started // the engine's walk has read the registry
	seed(t, ca, app)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ce != ca {
		f.finishSeed(ce)
	}
	f.finishSeed(ca)
	if !published(t, appClient, caller, target) {
		t.Fatal("the caller whose walk overlapped the engine's never linked")
	}
}

// TestFrozenRelinkOnlyForMissedPeers: a lone frozen path walks once; a path
// whose read already saw the installing registration owes nothing; installs
// during the seed coalesce into one re-link walk; a watched source ignores
// the notification.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestFrozenRelinkOnlyForMissedPeers(t *testing.T) {
	t.Run("lone path", func(t *testing.T) {
		f := newRelinkFixture(t)
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		c, _ := f.component(eng)
		walks := countWalks(eng, "client.go")
		seed(t, c, eng)
		f.finishSeed(c)
		if n := walks.Load(); n != 1 || eng.relinkOwed.Load() {
			t.Fatalf("lone path walks = %d, owed %v; want 1, false", n, eng.relinkOwed.Load())
		}
	})

	t.Run("two installs during the seed are one re-link", func(t *testing.T) {
		f := newRelinkFixture(t)
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca, _ := f.component(app)
		walks := countWalks(app, "component.go")
		seed(t, ca, app)
		for _, sys := range []string{"engine", "lib"} {
			root := t.TempDir()
			writeFiles(t, root, map[string]string{"go.mod": "module example.org/" + sys + "\n", "x/x.go": "package x\n\nfunc X() {}\n"})
			pw := newPeerPath(t, peerAuth, sys, root)
			c, _ := f.component(pw)
			seed(t, c, pw)
		}
		f.finishSeed(ca)
		if n := walks.Load(); n != 2 {
			t.Fatalf("caller walks = %d, want 2 (seed and one coalesced re-link)", n)
		}
	})

	t.Run("a watched source ignores the notification", func(t *testing.T) {
		f := newRelinkFixture(t)
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca, _ := f.component(app)
		ca.config.WatchEnabled = true
		walks := countWalks(app, "component.go")
		seed(t, ca, app)
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ce, _ := f.component(eng)
		seed(t, ce, eng)
		f.finishSeed(ca)
		if n := walks.Load(); n != 1 || app.relinkOwed.Load() {
			t.Fatalf("watched caller walks = %d, owed %v; want 1, false", n, app.relinkOwed.Load())
		}
	})
}

// TestFrozenRelinkRefusesChangedInputs: a re-link whose walk did not resolve
// against the seed's inputs publishes nothing and keeps its view; an edit
// inside an excluded nested checkout changes nothing it resolves against.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestFrozenRelinkRefusesChangedInputs(t *testing.T) {
	target := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
	caller := subscribeVerbID(peerAuth)
	const replaced = "module example.org/app\n\nreplace example.org/engine => ../engine\n"
	// notes type-checks on its own, so a lost input shows as a provider change.
	notes := map[string]string{
		"notes/e.go":     "package notes\n\nimport _ \"embed\"\n\n//go:embed note.txt\nvar note string\n",
		"notes/note.txt": "note\n",
	}
	extra := map[string]string{"component/a.go": "package component\n\nfunc a() {}\n", "component/b.go": "package component\n\nfunc b() {}\n"}

	cases := []struct {
		name    string
		gomod   string
		files   map[string]string
		change  func(t *testing.T, root string, app *pathWatcher)
		refuses bool
	}{
		{name: "a Go file edited", change: func(t *testing.T, root string, _ *pathWatcher) {
			writeFiles(t, root, map[string]string{"component/a.go": "package component\n\nfunc a() { b() }\n"})
		}, refuses: true},
		{name: "a Go file rewritten keeping its size and modification time", change: func(t *testing.T, root string, _ *pathWatcher) {
			// The package scan signs files by name, size and time, so only the
			// content hash sees this edit.
			path := filepath.Join(root, "component/a.go")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{"component/a.go": "package component\n\nfunc z() {}\n"})
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}, refuses: true},
		{name: "a Go file added", change: func(t *testing.T, root string, _ *pathWatcher) {
			writeFiles(t, root, map[string]string{"component/c.go": "package component\n\nfunc c() {}\n"})
		}, refuses: true},
		{name: "a Go file deleted", change: func(t *testing.T, root string, _ *pathWatcher) {
			if err := os.Remove(filepath.Join(root, "component/b.go")); err != nil {
				t.Fatal(err)
			}
		}, refuses: true},
		{name: "only go.mod: a covering replace removed", gomod: replaced, change: func(t *testing.T, root string, _ *pathWatcher) {
			writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n"})
		}, refuses: true},
		{name: "only go.mod: the root module renamed", change: func(t *testing.T, root string, _ *pathWatcher) {
			writeFiles(t, root, map[string]string{"go.mod": "module example.org/renamed\n"})
		}, refuses: true},
		{name: "a replace removed during the walk and restored", gomod: replaced, change: func(t *testing.T, root string, app *pathWatcher) {
			var n atomic.Int32
			app.walkFileDone = func(string) {
				switch n.Add(1) {
				case 1:
					writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n"})
				case 3:
					writeFiles(t, root, map[string]string{"go.mod": replaced})
				}
			}
		}, refuses: true},
		{name: "only go.mod: the go version changed", gomod: "module example.org/app\n\ngo 1.22\n", change: func(t *testing.T, root string, _ *pathWatcher) {
			// The hand pass reads no go version; the type checker does (a
			// range over an int stops checking under 1.21: #716 review 1,
			// finding 6). Size and modification time are kept, so only the
			// type-check inputs see the edit.
			path := filepath.Join(root, "go.mod")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n\ngo 1.21\n"})
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
		}, refuses: true},
		{name: "only an embedded file deleted", files: notes, change: func(t *testing.T, root string, _ *pathWatcher) {
			// Only the go command reads note.txt, and an accepted re-link
			// reuses the seed's type check instead of running it, so the
			// deletion changes nothing (#716 review 2 and 3, finding 6).
			if err := os.Remove(filepath.Join(root, "notes/note.txt")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a GOWORK file outside the root edited", files: notes, change: func(t *testing.T, _ string, _ *pathWatcher) {
			// The loader pins GOWORK to the root's own go.work (none here), so
			// a workspace file the environment names is never read and its
			// edit changes nothing (#716 review 2, findings 1 and 6).
			writeFiles(t, filepath.Dir(os.Getenv("GOWORK")), map[string]string{"go.work": "go 1.22\n"})
		}},
		{name: "an excluded nested checkout edited", change: func(t *testing.T, root string, _ *pathWatcher) {
			writeFiles(t, root, map[string]string{".worktrees/other/x.go": "package x\n\nfunc Y() {}\n"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRelinkFixture(t)
			root := t.TempDir()
			gomod := tc.gomod
			if gomod == "" {
				gomod = "module example.org/app\n"
			}
			files := map[string]string{"go.mod": gomod, appCallerRel: appCallerSrc, ".worktrees/other/x.go": "package x\n\nfunc X() {}\n"}
			for k, v := range extra {
				files[k] = v
			}
			for k, v := range tc.files {
				files[k] = v
			}
			writeFiles(t, root, files)
			work := filepath.Join(t.TempDir(), "go.work")
			writeFiles(t, filepath.Dir(work), map[string]string{"go.work": "go 1.22\n\nuse " + root + "\n"})
			t.Setenv("GOWORK", work)
			app := newPeerPath(t, peerAuth, "app", root)
			ca, client := f.component(app)
			seed(t, ca, app)
			f.wait(ca)
			reg, _ := f.reg.paths[peerAuth][app]
			before := msgCount(client)

			tc.change(t, root, app)
			eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
			ce, _ := f.component(eng)
			seed(t, ce, eng)
			f.finishSeed(ca)

			if tc.refuses {
				if n := msgCount(client); n != before {
					t.Fatalf("a refused re-link published %d messages", n-before)
				}
				if f.reg.paths[peerAuth][app].view != reg.view {
					t.Fatal("a refused re-link replaced the view")
				}
				return
			}
			if !published(t, client, caller, target) {
				t.Fatal("an edit the resolver never reads refused the re-link")
			}
		})
	}
}

// TestFrozenRelinkReusesTheSeedCheck: a guarded re-link applies the seed's
// type check rather than running the go command again, so a replacement
// module's source, which neither the hand pass nor the module files show,
// cannot change what it publishes: zero publications whether or not it
// changed, and T keeps implementing I (#716 review 3, finding 6).
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestFrozenRelinkReusesTheSeedCheck(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command on PATH")
	}
	f := newRelinkFixture(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":        "module example.org/app\n\ngo 1.22\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"c/c.go":        "package c\n\nimport \"example.com/dep\"\n\ntype I interface{ Run(int) }\n\ntype T struct{}\n\nfunc (T) Run(dep.Arg) {}\n",
		"../dep/go.mod": "module example.com/dep\n\ngo 1.22\n",
		"../dep/arg.go": "package dep\n\ntype Arg = int\n",
	})
	app := newPeerPath(t, peerAuth, "app", root)
	ca, client := f.component(app)
	seed(t, ca, app)
	f.wait(ca)
	if err := ca.publisher.WaitSettled(f.ctx); err != nil {
		t.Fatal(err)
	}
	tt := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeStruct, "T", "c/c.go").ID
	ii := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeInterface, "I", "c/c.go").ID
	// seen reports whether T was published, and with I among its implements.
	seen := func() (published, implements bool) {
		client.mu.Lock()
		defer client.mu.Unlock()
		for _, m := range client.msgs {
			var v any
			if err := json.Unmarshal(m, &v); err != nil {
				t.Fatal(err)
			}
			walkTriples(v, func(s, p string, o any) {
				published = published || s == tt
				implements = implements || s == tt && p == semsourceast.CodeImplements && o == ii
			})
		}
		return published, implements
	}
	if _, ok := seen(); !ok {
		t.Fatal("seed: T does not implement I")
	}

	relink := func(step string) {
		t.Helper()
		before := msgCount(client)
		_, n, err := ca.reindexPathGuarded(f.ctx, app, ca.relinkGuard(app))
		if err != nil {
			t.Fatalf("%s: re-link: %v", step, err)
		}
		if err := ca.publisher.WaitSettled(f.ctx); err != nil {
			t.Fatal(err)
		}
		if n != 0 || msgCount(client) != before {
			t.Errorf("%s: the re-link published %d files, %d messages; want none", step, n, msgCount(client)-before)
		}
	}
	relink("unchanged")
	writeFiles(t, root, map[string]string{"../dep/arg.go": "package dep\n\ntype Arg = string\n"})
	relink("replacement module changed")
	client.mu.Lock()
	client.msgs = nil
	client.mu.Unlock()
	if _, _, err := ca.reindexPathGuarded(f.ctx, app, nil); err != nil {
		t.Fatal(err)
	}
	if err := ca.publisher.WaitSettled(f.ctx); err != nil {
		t.Fatal(err)
	}
	// Control: a pass that does run the go command sees the change.
	if pub, impl := seen(); !pub || impl {
		t.Errorf("an unguarded reindex: T published %v, implements I %v; want published without I", pub, impl)
	}
}

// TestPeerRegistryMarksOnlyReadersThatMissedTheView: a first install marks a
// frozen reader whose last read did not see the installing path, never the
// installing path itself, and never a reader whose last read saw that path,
// as after a withdrawal and a second first install.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestPeerRegistryMarksOnlyReadersThatMissedTheView(t *testing.T) {
	reg := newPeerRegistry()
	owner := &Component{authority: peerAuth}
	x, early, late := &pathWatcher{}, &pathWatcher{}, &pathWatcher{}
	view := &golang.View{ModulePath: "example.org/x"}

	reg.read(peerAuth, early, owner)
	reg.read(peerAuth, x, owner)
	reg.install(peerAuth, owner, x, view)
	if !early.relinkOwed.Load() || x.relinkOwed.Load() {
		t.Fatalf("after x's first install: early owed %v, x owed %v; want true, false", early.relinkOwed.Load(), x.relinkOwed.Load())
	}
	reg.read(peerAuth, late, owner) // sees x
	reg.withdraw(peerAuth, x)
	reg.install(peerAuth, owner, x, view)
	if late.relinkOwed.Load() {
		t.Fatal("a reader whose last read saw x was marked by x's second first install")
	}
}

// TestAStoppedSourceTakesNoRelinkWork: once a frozen source's registry
// entries are closed (Stop), a walk still reading registers nothing and a
// later first install neither marks it nor starts its worker; reopened
// (Start), the same reads are recorded and a first install starts one.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestAStoppedSourceTakesNoRelinkWork(t *testing.T) {
	f := newRelinkFixture(t)
	app := newPeerPath(t, peerAuth, "app", appRoot(t))
	ca, _ := f.component(app)
	ca.relinkCtx = f.ctx
	ca.seedDone.Store(true)
	other := &Component{authority: peerAuth}

	t.Run("a read after close, then an install", func(t *testing.T) {
		f.reg.close(ca)
		f.reg.read(peerAuth, app, ca)
		if _, kept := f.reg.reads[app]; kept {
			t.Fatal("a read after close registered the stopped source")
		}
		f.reg.install(peerAuth, other, &pathWatcher{}, &golang.View{ModulePath: "example.org/x"})
		if app.relinkOwed.Load() || ca.relinkRunning.Load() {
			t.Fatalf("stopped source: owed %v, worker %v; want neither", app.relinkOwed.Load(), ca.relinkRunning.Load())
		}
	})
	t.Run("a read before close, an install after", func(t *testing.T) {
		f.reg.open(ca)
		f.reg.read(peerAuth, app, ca)
		f.reg.close(ca)
		f.reg.install(peerAuth, other, &pathWatcher{}, &golang.View{ModulePath: "example.org/y"})
		ca.relinkMissedPeers()
		if app.relinkOwed.Load() || ca.relinkRunning.Load() {
			t.Fatalf("stopped source: owed %v, worker %v; want neither", app.relinkOwed.Load(), ca.relinkRunning.Load())
		}
	})
	t.Run("reopened", func(t *testing.T) {
		f.reg.open(ca)
		f.reg.read(peerAuth, app, ca)
		f.reg.install(peerAuth, other, &pathWatcher{}, &golang.View{ModulePath: "example.org/z"})
		f.wait(ca)
		if app.relinkOwed.Load() {
			t.Fatal("a running source's mark was not taken by its worker")
		}
	})
}
