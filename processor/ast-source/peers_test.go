package astsource

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

var (
	peerAuth  = entityid.Authority{Org: "acme", Platform: "test"}
	otherAuth = entityid.Authority{Org: "other", Platform: "test"}
)

const (
	engineClientSrc = "package natsclient\n\ntype Client struct{}\n\nfunc (c *Client) SubscribeForRequests() {}\n"
	appCallerSrc    = "package component\n\nimport \"example.org/engine/natsclient\"\n\ntype Component struct{ client *natsclient.Client }\n\nfunc (c *Component) subscribeVerb() { c.client.SubscribeForRequests() }\n\nfunc later() { natsclient.Later() }\n"
	appCallerRel    = "component/component.go"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func engineRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"go.mod": "module example.org/engine\n", "natsclient/client.go": engineClientSrc})
	return root
}

func appRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n", appCallerRel: appCallerSrc})
	return root
}

// newPeerPath is one Go watch path with its own parser under authority auth.
func newPeerPath(t *testing.T, auth entityid.Authority, system, root string) *pathWatcher {
	t.Helper()
	parser, err := semsourceast.DefaultRegistry.CreateParser("go", auth, system, root)
	if err != nil {
		t.Fatal(err)
	}
	return &pathWatcher{
		root:         root,
		scopedSystem: system,
		owner:        "ast-source",
		config:       WatchPathConfig{Org: auth.Org, Project: system},
		parsers:      map[string]semsourceast.FileParser{"go": parser},
		routes:       map[string]string{".go": "go"},
		excludes:     map[string]bool{},
	}
}

// newPeerComponent is an AST source over paths, publishing through a started
// recording publisher and sharing reg.
func newPeerComponent(t *testing.T, reg *peerRegistry, auth entityid.Authority, paths ...*pathWatcher) *Component {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	c := &Component{
		authority:  auth,
		logger:     logger,
		bodyStore:  newFakeStore(),
		publisher:  startedPublisher(t, logger),
		distinct:   entitypub.NewDistinctTracker(),
		fileHashes: make(map[string]string),
		watchers:   paths,
		peers:      reg,
	}
	for _, pw := range paths {
		c.admitLookups(pw, pw.parsers["go"])
	}
	return c
}

func startedPublisher(t *testing.T, logger *slog.Logger, opts ...entitypub.Option) *entitypub.Publisher {
	t.Helper()
	pub, err := entitypub.New(&recordingClient{}, logger, opts...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()); cancel() })
	return pub
}

// refusingPublisher is never started and holds one message, so every
// publication after the first is refused at once.
func refusingPublisher(t *testing.T, logger *slog.Logger) *entitypub.Publisher {
	t.Helper()
	pub, err := entitypub.New(&recordingClient{}, logger, entitypub.WithCapacity(1), entitypub.WithSendTimeout(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func seed(t *testing.T, c *Component, pw *pathWatcher) {
	t.Helper()
	if _, err := c.seedPath(testCtx(t), pw); err != nil {
		t.Fatalf("seed %s: %v", pw.root, err)
	}
}

func reindex(t *testing.T, c *Component, pw *pathWatcher) {
	t.Helper()
	if _, _, err := c.reindexPath(testCtx(t), pw); err != nil {
		t.Fatalf("reindex %s: %v", pw.root, err)
	}
}

// callerCalls parses the app path's caller file in a full pass and returns
// the calls of entity id.
func callerCalls(t *testing.T, c *Component, pw *pathWatcher, id string) []string {
	t.Helper()
	results, err := c.parseDirectory(testCtx(t), pw)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		for _, e := range r.Entities {
			if e.ID == id {
				return e.Calls
			}
		}
	}
	t.Fatalf("no entity %s in %s", id, pw.root)
	return nil
}

func subscribeVerbID(auth entityid.Authority) string {
	return semsourceast.NewScopedCodeEntity(auth, "golang", "app", semsourceast.TypeMethod, []string{"Component"}, "subscribeVerb", appCallerRel).ID
}

func engineMethodID(auth entityid.Authority, system, name, rel string) string {
	return semsourceast.NewScopedCodeEntity(auth, "golang", system, semsourceast.TypeMethod, []string{"Client"}, name, rel).ID
}

func laterID() string {
	return semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "later", appCallerRel).ID
}

// TestPeerRegistry: views register per watch path, become usable after a
// path's first successful pass, refresh and withdraw with their component, and
// serve only a unique owner within one authority. Run with -race.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerRegistry(t *testing.T) {
	target := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
	caller := subscribeVerbID(peerAuth)

	t.Run("startup", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
			t.Fatalf("linked before the engine's first pass: %v", got)
		}
		seed(t, ce, eng)
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("after the engine's first pass the caller calls %v, want %s", got, target)
		}
	})

	t.Run("publication_gate", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		engRoot := engineRoot(t)
		eng := newPeerPath(t, peerAuth, "engine", engRoot)
		ca := newPeerComponent(t, reg, peerAuth, app)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		ce.publisher = refusingPublisher(t, ce.logger)
		seed(t, ce, eng)
		if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
			t.Fatalf("a refused first publication exposed the ID: %v", got)
		}
		ce.publisher = startedPublisher(t, ce.logger)
		reindex(t, ce, eng) // the refused file is republished, and accepted
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("after the successful retry the caller calls %v, want %s", got, target)
		}

		// A later refused pass keeps the previous view, and so does a
		// cancelled one.
		renamed := engineMethodID(peerAuth, "engine", "Subscribe", "natsclient/client.go")
		writeFiles(t, engRoot, map[string]string{"natsclient/client.go": "package natsclient\n\ntype Client struct{}\n\nfunc (c *Client) Subscribe() {}\n"})
		ce.publisher = refusingPublisher(t, ce.logger)
		_, _, _ = ce.reindexPath(testCtx(t), eng)
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		ce.publisher = startedPublisher(t, ce.logger)
		_, _, _ = ce.reindexPath(cancelled, eng)
		got := callerCalls(t, ca, app, caller)
		if !slices.Contains(got, target) || slices.Contains(got, renamed) {
			t.Fatalf("after a refused and a cancelled pass the caller calls %v, want the previous view's %s", got, target)
		}
	})

	t.Run("concurrent_refresh", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		const rounds = 20
		var wg sync.WaitGroup
		start := make(chan struct{})
		misses := make(chan []string, rounds)
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			for range rounds {
				_, _, _ = ce.reindexPath(context.Background(), eng)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			for range rounds {
				results, err := ca.parseDirectory(context.Background(), app)
				if err != nil {
					misses <- []string{err.Error()}
					continue
				}
				for _, r := range results {
					for _, e := range r.Entities {
						if e.ID == caller && !slices.Contains(e.Calls, target) {
							misses <- e.Calls
						}
					}
				}
			}
		}()
		close(start)
		wg.Wait()
		close(misses)
		for m := range misses {
			t.Errorf("a pass during a refresh resolved %v, want %s", m, target)
		}
	})

	t.Run("stop_and_replacement", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		root := engineRoot(t)
		old := newPeerPath(t, peerAuth, "engine", root)
		replacement := newPeerPath(t, peerAuth, "engine", root)
		ca := newPeerComponent(t, reg, peerAuth, app)
		cOld := newPeerComponent(t, reg, peerAuth, old)
		cNew := newPeerComponent(t, reg, peerAuth, replacement)
		seed(t, cOld, old)
		seed(t, cNew, replacement)
		if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
			t.Fatalf("two claimants of example.org/engine still linked: %v", got)
		}
		cOld.running = true
		if err := cOld.Stop(testCtx(t)); err != nil {
			t.Fatal(err)
		}
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("the old component's late Stop removed its replacement: caller calls %v", got)
		}
		reindex(t, cOld, old) // a pass finishing after Stop cannot re-register
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("a pass after Stop re-registered the old path: caller calls %v", got)
		}
	})

	t.Run("restart", func(t *testing.T) {
		// Stop withdraws the engine's view and refuses a late pass; a later
		// Start lets its next pass serve the view again.
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		reg.close(ce)
		reindex(t, ce, eng)
		if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
			t.Fatalf("a stopped component's view still served the caller: %v", got)
		}
		reg.open(ce)
		reindex(t, ce, eng)
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("after a restart the caller calls %v, want %s", got, target)
		}
	})

	t.Run("duplicate_and_prefix_claims", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		short := t.TempDir()
		writeFiles(t, short, map[string]string{"go.mod": "module example.org/eng\n", "natsclient/client.go": engineClientSrc})
		ps := newPeerPath(t, peerAuth, "eng", short)
		seed(t, newPeerComponent(t, reg, peerAuth, ps), ps)
		if got := callerCalls(t, ca, app, caller); len(got) != 0 {
			t.Fatalf("example.org/eng served example.org/engine: %v", got)
		}
		// example.org/eng is not a slash-delimited prefix of
		// example.org/engine/natsclient, so it is no second claimant: the real
		// engine is the unique owner.
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		seed(t, newPeerComponent(t, reg, peerAuth, eng), eng)
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("example.org/eng made example.org/engine ambiguous: caller calls %v, want %s", got, target)
		}
	})

	t.Run("own_registration_is_no_claimant", func(t *testing.T) {
		// example.org/sdk (no v2/ directory) imports the separately indexed
		// example.org/sdk/v2. sdk's own view is a slash-delimited prefix of
		// that import path; were it eligible, it would be a second claimant
		// and the call would stay external.
		reg := newPeerRegistry()
		v2Root := t.TempDir()
		writeFiles(t, v2Root, map[string]string{
			"go.mod":    "module example.org/sdk/v2\n",
			"client.go": "package sdkv2\n\ntype Client struct{}\n\nfunc NewClient() *Client { return &Client{} }\n",
		})
		sdkRoot := t.TempDir()
		writeFiles(t, sdkRoot, map[string]string{
			"go.mod": "module example.org/sdk\n",
			"sdk.go": "package sdk\n\nimport \"example.org/sdk/v2\"\n\nfunc Build() { sdkv2.NewClient() }\n",
		})
		v2 := newPeerPath(t, peerAuth, "sdk-v2", v2Root)
		sdk := newPeerPath(t, peerAuth, "sdk", sdkRoot)
		cs := newPeerComponent(t, reg, peerAuth, sdk)
		seed(t, newPeerComponent(t, reg, peerAuth, v2), v2)
		seed(t, cs, sdk) // sdk's own view is now registered too
		build := semsourceast.NewCodeEntity(peerAuth, "golang", "sdk", semsourceast.TypeFunction, "Build", "sdk.go").ID
		newClient := semsourceast.NewCodeEntity(peerAuth, "golang", "sdk-v2", semsourceast.TypeFunction, "NewClient", "client.go").ID
		if got := callerCalls(t, cs, sdk, build); !slices.Equal(got, []string{newClient}) {
			t.Fatalf("Build calls %v, want [%s]", got, newClient)
		}
	})

	t.Run("authority_isolation", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, otherAuth, "engine", engineRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		seed(t, newPeerComponent(t, reg, otherAuth, eng), eng)
		if got := callerCalls(t, ca, app, caller); len(got) != 0 {
			t.Fatalf("a view of another authority served the caller: %v", got)
		}
	})

	t.Run("two_roots_in_one_component", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
		c := newPeerComponent(t, reg, peerAuth, app, eng)
		seed(t, c, app)
		seed(t, c, eng)
		if got := callerCalls(t, c, app, caller); !slices.Contains(got, target) {
			t.Fatalf("a sibling root of the same component was excluded: caller calls %v", got)
		}
	})

	t.Run("frozen_peer_checkout_changes", func(t *testing.T) {
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		root := engineRoot(t)
		eng := newPeerPath(t, peerAuth, "engine", root)
		ca := newPeerComponent(t, reg, peerAuth, app)
		seed(t, newPeerComponent(t, reg, peerAuth, eng), eng) // a single pass: frozen
		writeFiles(t, root, map[string]string{"natsclient/later.go": "package natsclient\n\nfunc Later() {}\n"})
		if got := callerCalls(t, ca, app, laterID()); !slices.Equal(got, []string{"external:example.org/engine/natsclient.Later"}) {
			t.Fatalf("a function the frozen peer never indexed was linked: %v", got)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("the frozen peer's checkout vanished and the link went with it: %v", got)
		}
	})
}

// TestPeerReconciliation: with the caller's bytes unchanged, its next full
// pass after the peer's updated index drops a renamed target and gains no
// edge to the new name, and follows a same-named method moved to another file.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerReconciliation(t *testing.T) {
	caller := subscribeVerbID(peerAuth)
	oldTarget := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")

	setup := func(t *testing.T) (ca, ce *Component, app, eng *pathWatcher, root string, rec *recordingReconciler, client *recordingClient) {
		reg := newPeerRegistry()
		root = engineRoot(t)
		app = newPeerPath(t, peerAuth, "app", appRoot(t))
		eng = newPeerPath(t, peerAuth, "engine", root)
		ca = newPeerComponent(t, reg, peerAuth, app)
		ce = newPeerComponent(t, reg, peerAuth, eng)
		rec = &recordingReconciler{}
		client = &recordingClient{}
		pub, err := entitypub.New(client, ca.logger, entitypub.WithReconcile(rec))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		pub.Start(ctx)
		t.Cleanup(func() { _ = pub.Stop(context.Background()); cancel() })
		ca.publisher = pub
		seed(t, ce, eng)
		seed(t, ca, app)
		return
	}
	lastCalls := func(t *testing.T, ca *Component, client *recordingClient) []string {
		t.Helper()
		if err := ca.publisher.WaitSettled(testCtx(t)); err != nil {
			t.Fatal(err)
		}
		f := &foldFixture{t: t, client: client}
		return f.payloadCalls(caller) // the last payload of the caller, even with no calls
	}

	t.Run("rename", func(t *testing.T) {
		ca, ce, app, eng, root, rec, client := setup(t)
		if got := lastCalls(t, ca, client); !slices.Contains(got, oldTarget) {
			t.Fatalf("seed published %v, want %s", got, oldTarget)
		}
		writeFiles(t, root, map[string]string{"natsclient/client.go": "package natsclient\n\ntype Client struct{}\n\nfunc (c *Client) Subscribe() {}\n"})
		reindex(t, ce, eng)
		reindex(t, ca, app)
		got := lastCalls(t, ca, client)
		if slices.Contains(got, oldTarget) {
			t.Fatalf("after reconciliation the caller still calls the old target: %v", got)
		}
		if renamed := engineMethodID(peerAuth, "engine", "Subscribe", "natsclient/client.go"); slices.Contains(got, renamed) {
			t.Fatalf("the renamed target gained the caller: %v", got)
		}
		if !slices.Contains(rec.reconciled(), caller) {
			t.Fatalf("the caller's republish was not reconciled: %v", rec.reconciled())
		}
	})

	t.Run("move_to_another_file", func(t *testing.T) {
		ca, ce, app, eng, root, rec, client := setup(t)
		writeFiles(t, root, map[string]string{
			"natsclient/client.go":    "package natsclient\n\ntype Client struct{}\n",
			"natsclient/subscribe.go": "package natsclient\n\nfunc (c *Client) SubscribeForRequests() {}\n",
		})
		reindex(t, ce, eng)
		reindex(t, ca, app)
		moved := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/subscribe.go")
		got := lastCalls(t, ca, client)
		if !slices.Contains(got, moved) || slices.Contains(got, oldTarget) {
			t.Fatalf("after the move the caller calls %v, want %s and not %s", got, moved, oldTarget)
		}
		if !slices.Contains(rec.reconciled(), caller) {
			t.Fatalf("the caller's republish was not reconciled: %v", rec.reconciled())
		}
	})
}

// TestPeerViewAdmission: a peer's view serves only declarations its pass
// published from the file that declares them, and only declarations whose
// bytes the pass parsed (review round 1 findings 1 and 2).
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerViewAdmission(t *testing.T) {
	appCalls := func(t *testing.T, ca *Component, app *pathWatcher, fn, rel string) []string {
		t.Helper()
		return callerCalls(t, ca, app, semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, fn, rel).ID)
	}
	libFunc := func(name, rel string) string {
		return semsourceast.NewCodeEntity(peerAuth, "golang", "lib", semsourceast.TypeFunction, name, rel).ID
	}
	libMethod := func(recv, name, rel string) string {
		return semsourceast.NewScopedCodeEntity(peerAuth, "golang", "lib", semsourceast.TypeMethod, []string{recv}, name, rel).ID
	}

	t.Run("folded_declarations_keep_their_own_file", func(t *testing.T) {
		// a/b/f.go and a-b/f.go sanitize to one file ID, so the fold keeps
		// one and drops the other whole. Their declarations mint the same IDs;
		// only the survivor's package may serve them.
		reg := newPeerRegistry()
		libRoot := t.TempDir()
		decls := "\n\ntype Client struct{}\n\nfunc (c *Client) Close() {}\n\nfunc Run() {}\n"
		writeFiles(t, libRoot, map[string]string{
			"go.mod":   "module example.org/lib\n",
			"a/b/f.go": "package b" + decls,
			"a-b/f.go": "package ab" + decls,
		})
		appSrc := "package use\n\nimport (\n\t\"example.org/lib/a-b\"\n\t\"example.org/lib/a/b\"\n)\n\n" +
			"func ViaAB(c *ab.Client) {\n\tab.Run()\n\tc.Close()\n}\n\n" +
			"func ViaB(c *b.Client) {\n\tb.Run()\n\tc.Close()\n}\n"
		appRootDir := t.TempDir()
		writeFiles(t, appRootDir, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": appSrc})
		lib := newPeerPath(t, peerAuth, "lib", libRoot)
		app := newPeerPath(t, peerAuth, "app", appRootDir)
		ca := newPeerComponent(t, reg, peerAuth, app)
		seed(t, newPeerComponent(t, reg, peerAuth, lib), lib)

		survivorFn, foldedFn, survivorRel := "ViaB", "ViaAB", "a/b/f.go"
		switch {
		case lib.isFolded("a-b/f.go") && !lib.isFolded("a/b/f.go"):
		case lib.isFolded("a/b/f.go") && !lib.isFolded("a-b/f.go"):
			survivorFn, foldedFn, survivorRel = "ViaAB", "ViaB", "a-b/f.go"
		default:
			t.Fatal("the fixture did not fold exactly one of a/b/f.go and a-b/f.go")
		}
		run, closeID := libFunc("Run", survivorRel), libMethod("Client", "Close", survivorRel)
		if got := appCalls(t, ca, app, survivorFn, "use/use.go"); !slices.Contains(got, run) || !slices.Contains(got, closeID) {
			t.Fatalf("%s (survivor's package) calls %v, want %s and %s", survivorFn, got, run, closeID)
		}
		if got := appCalls(t, ca, app, foldedFn, "use/use.go"); slices.Contains(got, run) || slices.Contains(got, closeID) {
			t.Fatalf("%s (folded package) borrowed the survivor's IDs: %v", foldedFn, got)
		}
	})

	t.Run("capped_type_is_no_hop", func(t *testing.T) {
		// a.go breaches a one-symbol cap and publishes its file only, so type
		// A is not admitted and its field is no hop to T.Run.
		reg := newPeerRegistry()
		libRoot := t.TempDir()
		writeFiles(t, libRoot, map[string]string{
			"go.mod":     "module example.org/lib\n",
			"lib/a.go":   "package lib\n\ntype A struct{ Field T }\n\nfunc Other() {}\n",
			"lib/t.go":   "package lib\n\ntype T struct{}\n",
			"lib/run.go": "package lib\n\nfunc (t *T) Run() {}\n",
		})
		appSrc := "package use\n\nimport \"example.org/lib/lib\"\n\nfunc Hop(a *lib.A) {\n\ta.Field.Run()\n}\n\nfunc Direct(t *lib.T) {\n\tt.Run()\n}\n"
		appRootDir := t.TempDir()
		writeFiles(t, appRootDir, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": appSrc})
		lib := newPeerPath(t, peerAuth, "lib", libRoot)
		app := newPeerPath(t, peerAuth, "app", appRootDir)
		ca := newPeerComponent(t, reg, peerAuth, app)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		cl.config.MaxSymbolsPerFile = 1
		seed(t, cl, lib)

		run := libMethod("T", "Run", "lib/run.go")
		if got := appCalls(t, ca, app, "Direct", "use/use.go"); !slices.Contains(got, run) {
			t.Fatalf("Direct calls %v, want the admitted %s", got, run)
		}
		if got := appCalls(t, ca, app, "Hop", "use/use.go"); slices.Contains(got, run) {
			t.Fatalf("a field of the capped type A was a hop: Hop calls %v", got)
		}
	})

	t.Run("edit_inside_the_pass_withholds_the_view", func(t *testing.T) {
		// New's file is parsed returning *A, then rewritten to return *Beta
		// before the view is built. The candidate is withheld; the next clean
		// pass serves what it parsed.
		reg := newPeerRegistry()
		libRoot := t.TempDir()
		writeFiles(t, libRoot, map[string]string{
			"go.mod":      "module example.org/lib\n",
			"lib/new.go":  "package lib\n\nfunc New() *A { return nil }\n",
			"lib/a.go":    "package lib\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n",
			"lib/beta.go": "package lib\n\ntype Beta struct{}\n\nfunc (b *Beta) Close() {}\n",
		})
		appSrc := "package use\n\nimport \"example.org/lib/lib\"\n\nfunc Use() {\n\tx := lib.New()\n\tx.Close()\n}\n"
		appRootDir := t.TempDir()
		writeFiles(t, appRootDir, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": appSrc})
		lib := newPeerPath(t, peerAuth, "lib", libRoot)
		app := newPeerPath(t, peerAuth, "app", appRootDir)
		ca := newPeerComponent(t, reg, peerAuth, app)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		newFile := filepath.Join(libRoot, "lib/new.go")
		edited := false
		lib.walkFileDone = func(path string) {
			if path == newFile && !edited {
				edited = true
				writeFiles(t, libRoot, map[string]string{"lib/new.go": "package lib\n\nfunc New() *Beta { return nil }\n"})
			}
		}
		seed(t, cl, lib)
		if !edited {
			t.Fatal("the walk never parsed lib/new.go")
		}

		aClose, betaClose := libMethod("A", "Close", "lib/a.go"), libMethod("Beta", "Close", "lib/beta.go")
		if got := appCalls(t, ca, app, "Use", "use/use.go"); slices.Contains(got, betaClose) || slices.Contains(got, aClose) {
			t.Fatalf("a view built across an edit inside the pass served the caller: %v", got)
		}
		reindex(t, cl, lib) // a clean pass parses the edited file
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, betaClose) || slices.Contains(got, aClose) {
			t.Fatalf("after a clean pass Use calls %v, want %s only", got, betaClose)
		}
	})
}
