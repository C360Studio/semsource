package astsource

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		appSrc := "package use\n\nimport \"example.org/lib/lib\"\n\nfunc Hop(a *lib.A) {\n\ta.Field.Run()\n}\n\nfunc Direct(t *lib.T) {\n\tt.Run()\n}\n\nfunc CallOther() {\n\tlib.Other()\n}\n"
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
		// The cap parsed a.go but published none of its symbols: Other is
		// declared once, and still never served.
		if got := appCalls(t, ca, app, "CallOther", "use/use.go"); !slices.Equal(got, []string{"external:example.org/lib/lib.Other"}) {
			t.Fatalf("CallOther calls %v, want the capped function kept external", got)
		}
	})

	// lib is a one-package peer module and app a consumer importing it.
	lib2 := func(t *testing.T, files map[string]string) (string, *pathWatcher) {
		t.Helper()
		root := t.TempDir()
		all := map[string]string{"go.mod": "module example.org/lib\n"}
		for k, v := range files {
			all[k] = v
		}
		writeFiles(t, root, all)
		return root, newPeerPath(t, peerAuth, "lib", root)
	}
	consumer := func(t *testing.T, reg *peerRegistry, src string) (*pathWatcher, *Component) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": src})
		app := newPeerPath(t, peerAuth, "app", root)
		return app, newPeerComponent(t, reg, peerAuth, app)
	}
	const useSrc = "package use\n\nimport \"example.org/lib/lib\"\n\nfunc Use() {\n\tx := lib.New()\n\tx.Close()\n}\n"
	aClose, bClose := libMethod("A", "Close", "lib/types.go"), libMethod("B", "Close", "lib/types.go")
	types := "package lib\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n\ntype B struct{}\n\nfunc (b *B) Close() {}\n"

	t.Run("edit_inside_the_pass_serves_what_the_pass_parsed", func(t *testing.T) {
		// New's file is parsed returning *A, then rewritten to return *B
		// before the view is built. The view describes the parsed bytes; the
		// next pass parses *B and serves B.Close only.
		reg := newPeerRegistry()
		root, lib := lib2(t, map[string]string{"lib/new.go": "package lib\n\nfunc New() *A { return nil }\n", "lib/types.go": types})
		app, ca := consumer(t, reg, useSrc)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		newFile := filepath.Join(root, "lib/new.go")
		edited := false
		lib.walkFileDone = func(path string) {
			if path == newFile && !edited {
				edited = true
				writeFiles(t, root, map[string]string{"lib/new.go": "package lib\n\nfunc New() *B { return nil }\n"})
			}
		}
		seed(t, cl, lib)
		if !edited {
			t.Fatal("the walk never parsed lib/new.go")
		}
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, aClose) || slices.Contains(got, bClose) {
			t.Fatalf("after a pass that parsed New() *A, Use calls %v, want %s only", got, aClose)
		}
		reindex(t, cl, lib)
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, bClose) || slices.Contains(got, aClose) {
			t.Fatalf("after a clean pass Use calls %v, want %s only", got, bClose)
		}
	})

	t.Run("same_size_and_mtime_edit_before_a_clean_sweep", func(t *testing.T) {
		// *A becomes *B with the file's length and modification time kept,
		// so a size+mtime package-scan cache would keep the old signature.
		// The sweep parses the new bytes, and the view serves them.
		reg := newPeerRegistry()
		root, lib := lib2(t, map[string]string{"lib/new.go": "package lib\n\nfunc New() *A { return nil }\n", "lib/types.go": types})
		app, ca := consumer(t, reg, useSrc)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		seed(t, cl, lib)
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, aClose) {
			t.Fatalf("after the seed Use calls %v, want %s", got, aClose)
		}
		newFile := filepath.Join(root, "lib/new.go")
		info, err := os.Stat(newFile)
		if err != nil {
			t.Fatal(err)
		}
		writeFiles(t, root, map[string]string{"lib/new.go": "package lib\n\nfunc New() *B { return nil }\n"})
		if err := os.Chtimes(newFile, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if after, err := os.Stat(newFile); err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
			t.Fatalf("the fixture changed the file's size or mtime: %v", err)
		}
		reindex(t, cl, lib)
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, bClose) || slices.Contains(got, aClose) {
			t.Fatalf("after a clean sweep of New() *B, Use calls %v, want %s only", got, bClose)
		}
	})

	t.Run("package_file_vanishes_after_its_parse", func(t *testing.T) {
		// The package's only production file is removed just after the
		// sweep parses it. The pass parsed and published it, so the view
		// still serves it; the next pass, which no longer finds it, does not.
		reg := newPeerRegistry()
		api := "package lib\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n\nfunc New() *A { return nil }\n"
		root, lib := lib2(t, map[string]string{"lib/api.go": api, "other/other.go": "package other\n\nfunc Other() {}\n"})
		app, ca := consumer(t, reg, useSrc)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		seed(t, cl, lib)
		closeID := libMethod("A", "Close", "lib/api.go")
		apiFile := filepath.Join(root, "lib/api.go")
		lib.walkFileDone = func(path string) {
			if path == apiFile {
				if err := os.Remove(apiFile); err != nil {
					t.Error(err)
				}
			}
		}
		reindex(t, cl, lib)
		lib.walkFileDone = nil
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, closeID) {
			t.Fatalf("the sweep parsed lib/api.go and the caller lost its target: %v", got)
		}
		reindex(t, cl, lib)
		if got := appCalls(t, ca, app, "Use", "use/use.go"); slices.Contains(got, closeID) {
			t.Fatalf("a pass without lib/api.go still served it: %v", got)
		}
	})

	t.Run("module_line_changed_after_parse", func(t *testing.T) {
		// After lib/a.go is parsed, go.mod's module line changes. The pass
		// serves the module it read before its walk (example.org/lib);
		// nothing is served under example.org/other until a pass reads it.
		reg := newPeerRegistry()
		root, lib := lib2(t, map[string]string{
			"lib/a.go": "package lib\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n",
			"lib/b.go": "package lib\n\nfunc New() *A { return nil }\n",
		})
		src := "package use\n\nimport (\n\told \"example.org/lib/lib\"\n\tnw \"example.org/other/lib\"\n)\n\n" +
			"func UseOld() {\n\tx := old.New()\n\tx.Close()\n}\n\nfunc UseNew() {\n\tx := nw.New()\n\tx.Close()\n}\n"
		app, ca := consumer(t, reg, src)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		seed(t, cl, lib)
		closeID := libMethod("A", "Close", "lib/a.go")
		aFile := filepath.Join(root, "lib/a.go")
		lib.walkFileDone = func(path string) {
			if path == aFile {
				writeFiles(t, root, map[string]string{"go.mod": "module example.org/other\n"})
			}
		}
		reindex(t, cl, lib)
		lib.walkFileDone = nil
		if got := appCalls(t, ca, app, "UseNew", "use/use.go"); slices.Contains(got, closeID) {
			t.Fatalf("a module line changed inside the pass served example.org/other: %v", got)
		}
		if got := appCalls(t, ca, app, "UseOld", "use/use.go"); !slices.Contains(got, closeID) {
			t.Fatalf("the previous view was not kept: UseOld calls %v", got)
		}
		reindex(t, cl, lib)
		if got := appCalls(t, ca, app, "UseNew", "use/use.go"); !slices.Contains(got, closeID) {
			t.Fatalf("after a consistent pass UseNew calls %v, want %s", got, closeID)
		}
	})

	t.Run("view_reads_nothing_after_the_walk", func(t *testing.T) {
		// Once the walk has parsed its last file, the source root's packages
		// become unreadable. A view that reopened a file, a directory or a
		// go.mod after the walk would fail and be withheld; it is built from
		// what the pass captured.
		reg := newPeerRegistry()
		root, lib := lib2(t, map[string]string{"lib/new.go": "package lib\n\nfunc New() *A { return nil }\n", "lib/types.go": types})
		app, ca := consumer(t, reg, useSrc)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		last := filepath.Join(root, "lib/types.go")
		libDir := filepath.Join(root, "lib")
		lib.walkFileDone = func(path string) {
			if path != last {
				return
			}
			if err := os.Chmod(libDir, 0); err != nil {
				t.Error(err)
			}
			if err := os.Chmod(filepath.Join(root, "go.mod"), 0); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() { _ = os.Chmod(libDir, 0o755) })
		seed(t, cl, lib)
		if _, err := os.ReadFile(filepath.Join(libDir, "new.go")); err == nil {
			t.Skip("the fixture could not make the package unreadable (running as root?)")
		}
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, aClose) {
			t.Fatalf("Use calls %v, want %s from the pass's own captures", got, aClose)
		}
	})

	t.Run("watch_parse_inside_the_pass_leaves_the_view_alone", func(t *testing.T) {
		// After the walk parses lib/new.go, the file changes and a watch
		// event parses it again. The pass's own results carry the declarations
		// it parsed, so the view serves New() *A; the next pass serves *B
		// (R1-A; this reverses task 3R2.2's withhold).
		reg := newPeerRegistry()
		root, lib := lib2(t, map[string]string{"lib/new.go": "package lib\n\nfunc New() *A { return nil }\n", "lib/types.go": types})
		app, ca := consumer(t, reg, useSrc)
		cl := newPeerComponent(t, reg, peerAuth, lib)
		newFile := filepath.Join(root, "lib/new.go")
		lib.walkFileDone = func(path string) {
			if path != newFile {
				return
			}
			writeFiles(t, root, map[string]string{"lib/new.go": "package lib\n\nfunc New() *B { return nil }\n"})
			if _, err := cl.parseFileWithWatcher(context.Background(), lib, newFile); err != nil {
				t.Error(err)
			}
		}
		seed(t, cl, lib)
		lib.walkFileDone = nil
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, aClose) || slices.Contains(got, bClose) {
			t.Fatalf("after a pass that parsed New() *A, Use calls %v, want %s only", got, aClose)
		}
		reindex(t, cl, lib)
		if got := appCalls(t, ca, app, "Use", "use/use.go"); !slices.Contains(got, bClose) || slices.Contains(got, aClose) {
			t.Fatalf("after a clean pass Use calls %v, want %s only", got, bClose)
		}
	})
}

// TestPeerRoundLimit: the cases review round 3 (record 7529594916) and the
// approval ruling 7529962718 found, under design.md § Round-limit read: a
// view is built from its own pass's results and the root go.mod that pass
// read (R1-A, R2-A), a file-only result supplies nothing (R3-A), and a caller
// attributes a call to another checkout only when its own module, as read for
// the pass or parse, has no package there.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerRoundLimit(t *testing.T) {
	engineAPI := "package engine\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n\nfunc New() *A { return nil }\n"
	engineClose := semsourceast.NewScopedCodeEntity(peerAuth, "golang", "engine", semsourceast.TypeMethod, []string{"A"}, "Close", "api.go").ID
	consumerOf := func(t *testing.T, reg *peerRegistry, oldPath, newPath string) (*pathWatcher, *Component) {
		t.Helper()
		src := "package use\n\nimport (\n\told \"" + oldPath + "\"\n\tnw \"" + newPath + "\"\n)\n\n" +
			"func UseOld() {\n\tx := old.New()\n\tx.Close()\n}\n\nfunc UseNew() {\n\tx := nw.New()\n\tx.Close()\n}\n"
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": src})
		app := newPeerPath(t, peerAuth, "app", root)
		return app, newPeerComponent(t, reg, peerAuth, app)
	}
	useCalls := func(t *testing.T, c *Component, app *pathWatcher, fn string) []string {
		t.Helper()
		return callerCalls(t, c, app, semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, fn, "use/use.go").ID)
	}

	t.Run("watch_parse_after_a_module_change_inside_the_pass", func(t *testing.T) {
		// Finding 1, watch case (task 3R3.1): the pass parses api.go under
		// example.org/engine, the module line then becomes
		// example.org/engine-v2, and a watch parse of the unchanged api.go
		// runs before the view installs.
		reg := newPeerRegistry()
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"go.mod": "module example.org/engine\n", "api.go": engineAPI})
		eng := newPeerPath(t, peerAuth, "engine", root)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		app, ca := consumerOf(t, reg, "example.org/engine", "example.org/engine-v2")
		api := filepath.Join(root, "api.go")
		eng.walkFileDone = func(path string) {
			if path != api {
				return
			}
			writeFiles(t, root, map[string]string{"go.mod": "module example.org/engine-v2\n"})
			if _, err := ce.parseFileWithWatcher(context.Background(), eng, api); err != nil {
				t.Error(err)
			}
		}
		seed(t, ce, eng)
		if got := useCalls(t, ca, app, "UseNew"); slices.Contains(got, engineClose) {
			t.Fatalf("a module name the pass never read served the caller: %v", got)
		}
		if got := useCalls(t, ca, app, "UseOld"); !slices.Contains(got, engineClose) {
			t.Fatalf("the module the pass read was not served: UseOld calls %v", got)
		}
	})

	t.Run("clean_sweep_after_a_same_size_and_mtime_module_change", func(t *testing.T) {
		// Finding 1, clean-sweep case (task 3R3.2): the module line changes
		// with go.mod's size and mtime kept; the sweep reads it uncached.
		reg := newPeerRegistry()
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"go.mod": "module example.org/engine\n", "api.go": engineAPI})
		eng := newPeerPath(t, peerAuth, "engine", root)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		app, ca := consumerOf(t, reg, "example.org/engine", "example.org/enginx")
		seed(t, ce, eng)
		if got := useCalls(t, ca, app, "UseOld"); !slices.Contains(got, engineClose) {
			t.Fatalf("after the seed UseOld calls %v, want %s", got, engineClose)
		}
		renameModuleKeepingStat(t, root, "module example.org/enginx\n")
		reindex(t, ce, eng)
		if got := useCalls(t, ca, app, "UseNew"); !slices.Contains(got, engineClose) {
			t.Fatalf("after a clean sweep of the renamed module UseNew calls %v, want %s", got, engineClose)
		}
		if got := useCalls(t, ca, app, "UseOld"); slices.Contains(got, engineClose) {
			t.Fatalf("the old module name still served the caller: %v", got)
		}
	})

	t.Run("file_only_result_supplies_nothing", func(t *testing.T) {
		// Finding 2 (task 3R3.3): generated files the asset guard publishes
		// as file entities only, in another directory and in the served
		// package, supply no target; the rest links on the seed and refreshes
		// on later sweeps, also when the guarded files arrive after a seed.
		blob := func(pkg, fn string) string {
			return "package " + pkg + "\n\nconst Blob = \"" + strings.Repeat("x", 6000) + "\"\n\nfunc " + fn + "() {}\n"
		}
		guarded := map[string]string{"gen/gen.go": blob("gen", "Gen"), "natsclient/blob.go": blob("natsclient", "Blob")}
		callerSrc := "package component\n\nimport (\n\t\"example.org/engine/gen\"\n\t\"example.org/engine/natsclient\"\n)\n\n" +
			"type Component struct{ client *natsclient.Client }\n\nfunc (c *Component) subscribeVerb() { c.client.SubscribeForRequests() }\n\n" +
			"func guarded() {\n\tgen.Gen()\n\tnatsclient.Blob()\n}\n"
		target := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		for _, late := range []bool{false, true} {
			reg := newPeerRegistry()
			root := engineRoot(t)
			if !late {
				writeFiles(t, root, guarded)
			}
			eng := newPeerPath(t, peerAuth, "engine", root)
			ce := newPeerComponent(t, reg, peerAuth, eng)
			appDir := t.TempDir()
			writeFiles(t, appDir, map[string]string{"go.mod": "module example.org/app\n", appCallerRel: callerSrc})
			app := newPeerPath(t, peerAuth, "app", appDir)
			ca := newPeerComponent(t, reg, peerAuth, app)
			seed(t, ce, eng)
			if late {
				writeFiles(t, root, guarded)
				reindex(t, ce, eng)
			}
			if got := callerCalls(t, ca, app, subscribeVerbID(peerAuth)); !slices.Contains(got, target) {
				t.Fatalf("late=%v: subscribeVerb calls %v, want %s", late, got, target)
			}
			guardedID := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "guarded", appCallerRel).ID
			if got := callerCalls(t, ca, app, guardedID); !slices.Equal(got, []string{"external:example.org/engine/gen.Gen", "external:example.org/engine/natsclient.Blob"}) {
				t.Fatalf("late=%v: a file-only file supplied a target: guarded calls %v", late, got)
			}
			// A later sweep still refreshes the view: a renamed method drops
			// the caller.
			writeFiles(t, root, map[string]string{"natsclient/client.go": "package natsclient\n\ntype Client struct{}\n\nfunc (c *Client) Subscribe() {}\n"})
			reindex(t, ce, eng)
			if got := callerCalls(t, ca, app, subscribeVerbID(peerAuth)); slices.Contains(got, target) {
				t.Fatalf("late=%v: a sweep with a file-only file did not refresh the view: %v", late, got)
			}
		}
	})

	t.Run("claim_only_root_is_an_owner", func(t *testing.T) {
		// Finding 3 (task 3R3.4): a second root declaring example.org/engine
		// with only tests, or only go.mod, still claims the module; once its
		// source stops, the caller links.
		caller := subscribeVerbID(peerAuth)
		target := engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		for name, files := range map[string]map[string]string{
			"tests_only":  {"go.mod": "module example.org/engine\n", "natsclient/client_test.go": "package natsclient\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n"},
			"go_mod_only": {"go.mod": "module example.org/engine\n"},
			// Spellings the go command reads as example.org/engine (round 4
			// finding 2).
			"parenthesised": {"go.mod": "module (\n\texample.org/engine\n)\n"},
			"quoted_escape": {"go.mod": "module \"example.org/\\x65ngine\"\n"},
		} {
			reg := newPeerRegistry()
			app := newPeerPath(t, peerAuth, "app", appRoot(t))
			ca := newPeerComponent(t, reg, peerAuth, app)
			eng := newPeerPath(t, peerAuth, "engine", engineRoot(t))
			seed(t, newPeerComponent(t, reg, peerAuth, eng), eng)
			secondRoot := t.TempDir()
			writeFiles(t, secondRoot, files)
			second := newPeerPath(t, peerAuth, "engine-copy", secondRoot)
			cs := newPeerComponent(t, reg, peerAuth, second)
			seed(t, cs, second)
			if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
				t.Fatalf("%s: a second claimant of example.org/engine was ignored: %v", name, got)
			}
			cs.running = true
			if err := cs.Stop(testCtx(t)); err != nil {
				t.Fatal(err)
			}
			if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
				t.Fatalf("%s: after the second root stopped the caller calls %v, want %s", name, got, target)
			}
		}
	})

	t.Run("directory_split_between_modules_serves_no_package", func(t *testing.T) {
		// After lib/a.go is parsed, lib/ gains its own go.mod, so the pass
		// saw lib/ in two modules: it serves no package there (task 3R3.6),
		// and another package of the root module still links.
		reg := newPeerRegistry()
		root := t.TempDir()
		writeFiles(t, root, map[string]string{
			"go.mod":   "module example.org/engine\n",
			"lib/a.go": "package lib\n\ntype A struct{}\n\nfunc (a *A) Close() {}\n\nfunc New() *A { return nil }\n",
			"lib/b.go": "package lib\n\nfunc Extra() {}\n",
			"ok/ok.go": "package ok\n\nfunc Fine() {}\n",
		})
		eng := newPeerPath(t, peerAuth, "engine", root)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		src := "package use\n\nimport (\n\t\"example.org/engine/lib\"\n\t\"example.org/engine/ok\"\n)\n\n" +
			"func UseOld() {\n\tx := lib.New()\n\tx.Close()\n}\n\nfunc UseNew() {\n\tok.Fine()\n}\n"
		appDir := t.TempDir()
		writeFiles(t, appDir, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": src})
		app := newPeerPath(t, peerAuth, "app", appDir)
		ca := newPeerComponent(t, reg, peerAuth, app)
		aFile := filepath.Join(root, "lib/a.go")
		eng.walkFileDone = func(path string) {
			if path == aFile {
				writeFiles(t, root, map[string]string{"lib/go.mod": "module example.org/nested\n"})
			}
		}
		seed(t, ce, eng)
		if got := useCalls(t, ca, app, "UseOld"); len(got) != 2 || !strings.HasPrefix(got[0], "external:") {
			t.Fatalf("a directory the pass saw in two modules served the caller: %v", got)
		}
		fine := semsourceast.NewCodeEntity(peerAuth, "golang", "engine", semsourceast.TypeFunction, "Fine", "ok/ok.go").ID
		if got := useCalls(t, ca, app, "UseNew"); !slices.Equal(got, []string{fine}) {
			t.Fatalf("the rest of the view was not installed: UseNew calls %v, want [%s]", got, fine)
		}
	})

	t.Run("unreadable_root_go_mod_keeps_the_previous_view", func(t *testing.T) {
		// Task 3R3.8: a root go.mod that exists and cannot be read fails the
		// pass for peers. The defining path keeps its previous view, and a
		// caller whose own root module cannot be read links to no peer.
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		engRoot := engineRoot(t)
		eng := newPeerPath(t, peerAuth, "engine", engRoot)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		caller, target := subscribeVerbID(peerAuth), engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		engMod := filepath.Join(engRoot, "go.mod")
		if err := os.Chmod(engMod, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(engMod, 0o644) })
		if _, err := os.ReadFile(engMod); err == nil {
			t.Skip("the fixture could not make go.mod unreadable (running as root?)")
		}
		writeFiles(t, engRoot, map[string]string{"natsclient/client.go": "package natsclient\n\ntype Client struct{}\n\nfunc (c *Client) Subscribe() {}\n"})
		reindex(t, ce, eng)
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("a pass that could not read its go.mod replaced the previous view: caller calls %v", got)
		}
		appMod := filepath.Join(app.root, "go.mod")
		if err := os.Chmod(appMod, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(appMod, 0o644) })
		if got := callerCalls(t, ca, app, caller); slices.Contains(got, target) {
			t.Fatalf("a caller whose root go.mod could not be read linked to a peer: %v", got)
		}
	})

	t.Run("go_mod_declaring_no_module_keeps_the_previous_view", func(t *testing.T) {
		// A go.mod read while an editor rewrites it in place can be empty.
		// It declares no module, so the pass keeps its previous view rather
		// than withdrawing it (component review W1).
		reg := newPeerRegistry()
		app := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, app)
		engRoot := engineRoot(t)
		eng := newPeerPath(t, peerAuth, "engine", engRoot)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		writeFiles(t, engRoot, map[string]string{"go.mod": ""})
		reindex(t, ce, eng)
		caller, target := subscribeVerbID(peerAuth), engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		if got := callerCalls(t, ca, app, caller); !slices.Contains(got, target) {
			t.Fatalf("a go.mod declaring no module withdrew the previous view: caller calls %v", got)
		}
	})

	t.Run("caller_renaming_its_own_module_keeps_its_own_package", func(t *testing.T) {
		// Approval ruling 7529962718 (task 3R3.5a): with the caller's parser
		// warm on example.org/one, its go.mod becomes example.org/two (size
		// and mtime kept) and its file imports example.org/two/api, which its
		// own api/ still serves. Neither a full pass nor a watch parse links
		// the call to the separately indexed example.org/two.
		reg := newPeerRegistry()
		twoRoot := t.TempDir()
		writeFiles(t, twoRoot, map[string]string{"go.mod": "module example.org/two\n", "api/api.go": "package api\n\nfunc Run() {}\n"})
		two := newPeerPath(t, peerAuth, "two", twoRoot)
		seed(t, newPeerComponent(t, reg, peerAuth, two), two)
		peerRun := semsourceast.NewCodeEntity(peerAuth, "golang", "two", semsourceast.TypeFunction, "Run", "api/api.go").ID

		oneRoot := t.TempDir()
		useSrc := func(mod string) string {
			return "package use\n\nimport \"" + mod + "/api\"\n\nfunc F() {\n\tapi.Run()\n}\n"
		}
		writeFiles(t, oneRoot, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": "package api\n\nfunc Run() {}\n", "use/use.go": useSrc("example.org/one")})
		one := newPeerPath(t, peerAuth, "app", oneRoot)
		co := newPeerComponent(t, reg, peerAuth, one)
		seed(t, co, one) // warms the caller parser's module cache on example.org/one
		renameModuleKeepingStat(t, oneRoot, "module example.org/two\n")
		writeFiles(t, oneRoot, map[string]string{"use/use.go": useSrc("example.org/two")})

		fID := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "F", "use/use.go").ID
		watched, err := co.parseFileWithWatcher(context.Background(), one, filepath.Join(oneRoot, "use/use.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range watched.Entities {
			if e.ID == fID && slices.Contains(e.Calls, peerRun) {
				t.Fatalf("a watch parse linked the caller's own api.Run to the other checkout: %v", e.Calls)
			}
		}
		if got := callerCalls(t, co, one, fID); slices.Contains(got, peerRun) {
			t.Fatalf("a full pass linked the caller's own api.Run to the other checkout: %v", got)
		}
	})
}

// TestPeerNestedCallerRename: the own-module rule holds for a file of a
// nested module too: with the caller's parser warm on svc/'s example.org/one,
// svc/go.mod becomes example.org/two (size and mtime kept) and the file
// imports example.org/two/api, which svc/api still serves. No pass links the
// call to the separately indexed example.org/two (graph-event review finding 1).
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerNestedCallerRename(t *testing.T) {
	reg := newPeerRegistry()
	twoRoot := t.TempDir()
	writeFiles(t, twoRoot, map[string]string{"go.mod": "module example.org/two\n", "api/api.go": "package api\n\nfunc Run() {}\n"})
	two := newPeerPath(t, peerAuth, "two", twoRoot)
	seed(t, newPeerComponent(t, reg, peerAuth, two), two)
	peerRun := semsourceast.NewCodeEntity(peerAuth, "golang", "two", semsourceast.TypeFunction, "Run", "api/api.go").ID

	root := t.TempDir()
	useSrc := func(mod string) string {
		return "package use\n\nimport \"" + mod + "/api\"\n\nfunc F() {\n\tapi.Run()\n}\n"
	}
	writeFiles(t, root, map[string]string{
		"go.mod":         "module example.org/outer\n",
		"svc/go.mod":     "module example.org/one\n",
		"svc/api/api.go": "package api\n\nfunc Run() {}\n",
		"svc/use/use.go": useSrc("example.org/one"),
	})
	app := newPeerPath(t, peerAuth, "app", root)
	ca := newPeerComponent(t, reg, peerAuth, app)
	seed(t, ca, app) // warms the module cache on example.org/one
	renameModuleKeepingStat(t, filepath.Join(root, "svc"), "module example.org/two\n")
	writeFiles(t, root, map[string]string{"svc/use/use.go": useSrc("example.org/two")})

	fID := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "F", "svc/use/use.go").ID
	if got := callerCalls(t, ca, app, fID); slices.Contains(got, peerRun) {
		t.Fatalf("a full pass linked the nested module's own api.Run to the other checkout: %v", got)
	}
	watched, err := ca.parseFileWithWatcher(context.Background(), app, filepath.Join(root, "svc/use/use.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range watched.Entities {
		if e.ID == fID && slices.Contains(e.Calls, peerRun) {
			t.Fatalf("a watch parse linked the nested module's own api.Run to the other checkout: %v", e.Calls)
		}
	}
}

// renameModuleKeepingStat rewrites root's go.mod to content, which must be
// the same length, and restores its modification time, so a size+mtime cache
// cannot see the change.
func renameModuleKeepingStat(t *testing.T, root, content string) {
	t.Helper()
	gomod := filepath.Join(root, "go.mod")
	info, err := os.Stat(gomod)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(content)) != info.Size() {
		t.Fatalf("the replacement go.mod is %d bytes, want %d", len(content), info.Size())
	}
	writeFiles(t, root, map[string]string{"go.mod": content})
	if err := os.Chtimes(gomod, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// apiSrc is a package api with a function, a constructor and a method: the
// three ways a caller reaches another package's code.
const apiSrc = "package api\n\ntype C struct{}\n\nfunc (c *C) Do() {}\n\nfunc New() *C { return nil }\n\nfunc Run() {}\n"

func useAPISrc(imp string) string {
	return "package use\n\nimport \"" + imp + "\"\n\nfunc F() {\n\tapi.Run()\n}\n\nfunc G() {\n\tx := api.New()\n\tx.Do()\n}\n\nfunc H(c *api.C) {\n\tc.Do()\n}\n"
}

// apiCalls is what F, G and H of useAPISrc call when the api package is the
// one system declares at rel: F calls Run, G calls New and C.Do, H calls C.Do.
func apiCalls(system, rel string) map[string][]string {
	run := semsourceast.NewCodeEntity(peerAuth, "golang", system, semsourceast.TypeFunction, "Run", rel).ID
	newC := semsourceast.NewCodeEntity(peerAuth, "golang", system, semsourceast.TypeFunction, "New", rel).ID
	do := semsourceast.NewScopedCodeEntity(peerAuth, "golang", system, semsourceast.TypeMethod, []string{"C"}, "Do", rel).ID
	return map[string][]string{"F": {run}, "G": {newC, do}, "H": {do}}
}

// useCallsBoth returns what F, G and H of the file at rel call, by function,
// from a full pass and from a watch parse of the file.
func useCallsBoth(t *testing.T, c *Component, pw *pathWatcher, rel string) (full, watch map[string][]string) {
	t.Helper()
	full, watch = map[string][]string{}, map[string][]string{}
	for _, fn := range []string{"F", "G", "H"} {
		full[fn] = callerCalls(t, c, pw, semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, fn, rel).ID)
	}
	r, err := c.parseFileWithWatcher(context.Background(), pw, filepath.Join(pw.root, rel))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Entities {
		if _, ok := full[e.Name]; ok {
			watch[e.Name] = e.Calls
		}
	}
	return full, watch
}

// TestPeerOwnership is review round 4 (record 7530979752, ruling 7531034217):
// which checkout owns an import is decided from the module evidence on disk
// now, for the caller and for the directory the import names, on a full pass
// and on a watch parse, for a function call, a constructor and a method.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerOwnership(t *testing.T) {
	seedPeer := func(t *testing.T, reg *peerRegistry, files map[string]string) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "peer", root)
		seed(t, newPeerComponent(t, reg, peerAuth, pw), pw)
	}
	app := func(t *testing.T, reg *peerRegistry, files map[string]string) (*pathWatcher, *Component) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "app", root)
		return pw, newPeerComponent(t, reg, peerAuth, pw)
	}
	wantAll := func(t *testing.T, how string, got, want map[string][]string) {
		t.Helper()
		for fn, ids := range want {
			for _, id := range ids {
				if !slices.Contains(got[fn], id) {
					t.Errorf("%s: %s calls %v, want %s", how, fn, got[fn], id)
				}
			}
		}
	}
	wantNone := func(t *testing.T, how string, got, unwanted map[string][]string) {
		t.Helper()
		for fn, ids := range unwanted {
			for _, id := range ids {
				if slices.Contains(got[fn], id) {
					t.Errorf("%s: %s calls %v include the other checkout's %s", how, fn, got[fn], id)
				}
			}
		}
	}
	unreadable := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
		if _, err := os.ReadFile(path); err == nil {
			t.Skip("the fixture could not make a file unreadable (running as root?)")
		}
	}

	t.Run("nested_module_directory_is_not_the_callers", func(t *testing.T) {
		// The caller's api/ has its own go.mod (example.org/tools), so the go
		// command resolves example.org/one/api to the separate checkout that
		// declares it.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one/api\n", "api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{
			"go.mod": "module example.org/one\n", "api/go.mod": "module example.org/tools\n",
			"api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api"),
		})
		seed(t, c, pw)
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		wantAll(t, "full pass", full, apiCalls("peer", "api.go"))
		wantAll(t, "watch parse", watch, apiCalls("peer", "api.go"))
	})

	t.Run("renamed_caller_module_no_longer_owns_its_old_import", func(t *testing.T) {
		// With the caller's parser warm on example.org/one, its go.mod becomes
		// example.org/two (size and mtime kept) while the file still imports
		// example.org/one/api, which only the separate checkout now declares.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api")})
		seed(t, c, pw)
		renameModuleKeepingStat(t, pw.root, "module example.org/two\n")
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		wantAll(t, "full pass", full, apiCalls("peer", "api/api.go"))
		wantAll(t, "watch parse", watch, apiCalls("peer", "api/api.go"))
	})

	t.Run("permission_recovery_keeps_the_callers_own_package", func(t *testing.T) {
		// The caller's first pass cannot read its go.mod; permission is then
		// restored (size and mtime unchanged). The caller's own api stays its
		// own although a separate checkout serves the same import path.
		for name, layout := range map[string]struct {
			files      map[string]string
			gomod, use string
		}{
			"root":   {map[string]string{"go.mod": "module example.org/two\n", "api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/two/api")}, "go.mod", "use/use.go"},
			"nested": {map[string]string{"go.mod": "module example.org/outer\n", "svc/go.mod": "module example.org/two\n", "svc/api/api.go": apiSrc, "svc/use/use.go": useAPISrc("example.org/two/api")}, "svc/go.mod", "svc/use/use.go"},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/two\n", "api/api.go": apiSrc})
				pw, c := app(t, reg, layout.files)
				gomod := filepath.Join(pw.root, layout.gomod)
				unreadable(t, gomod)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, layout.use)
				wantNone(t, "full pass while unreadable", full, apiCalls("peer", "api/api.go"))
				wantNone(t, "watch parse while unreadable", watch, apiCalls("peer", "api/api.go"))
				if err := os.Chmod(gomod, 0o644); err != nil {
					t.Fatal(err)
				}
				full, watch = useCallsBoth(t, c, pw, layout.use)
				wantNone(t, "full pass", full, apiCalls("peer", "api/api.go"))
				wantNone(t, "watch parse", watch, apiCalls("peer", "api/api.go"))
			})
		}
	})

	t.Run("permission_recovery_restores_the_peer_link", func(t *testing.T) {
		// The reverse direction: once the caller's go.mod is readable again,
		// an import its module does not have links to the checkout serving it.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/two\n", "api/api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{"go.mod": "module example.org/app\n", "use/use.go": useAPISrc("example.org/two/api")})
		gomod := filepath.Join(pw.root, "go.mod")
		unreadable(t, gomod)
		seed(t, c, pw)
		if err := os.Chmod(gomod, 0o644); err != nil {
			t.Fatal(err)
		}
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		wantAll(t, "full pass", full, apiCalls("peer", "api/api.go"))
		wantAll(t, "watch parse", watch, apiCalls("peer", "api/api.go"))
	})

	t.Run("nested_caller_importing_the_root_module_stays_local", func(t *testing.T) {
		// tools/ is its own module and reaches the repository's root module
		// through replace, so example.org/one/api is the repository's own api,
		// although a separate checkout of example.org/one serves it too (graph
		// review of 54bab86).
		// The same through a go.work workspace, without replace.
		for name, extra := range map[string]map[string]string{
			"replace":   {"tools/go.mod": "module example.org/one/tools\n\nrequire example.org/one v0.0.0\n\nreplace example.org/one => ../\n"},
			"workspace": {"tools/go.mod": "module example.org/one/tools\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t./tools\n)\n"},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc})
				files := map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc, "tools/use/use.go": useAPISrc("example.org/one/api")}
				for k, v := range extra {
					files[k] = v
				}
				pw, c := app(t, reg, files)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, "tools/use/use.go")
				wantNone(t, "full pass", full, apiCalls("peer", "api/api.go"))
				wantNone(t, "watch parse", watch, apiCalls("peer", "api/api.go"))
			})
		}
	})

	t.Run("caller_own_package_stays_local", func(t *testing.T) {
		// The positive local case: the caller's module has the package, so a
		// checkout serving the same import path is not chosen.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api")})
		seed(t, c, pw)
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		wantNone(t, "full pass", full, apiCalls("peer", "api/api.go"))
		wantNone(t, "watch parse", watch, apiCalls("peer", "api/api.go"))
		wantAll(t, "full pass", full, apiCalls("app", "api/api.go"))
	})

	t.Run("linked_manifest_lookup_error_keeps_the_view", func(t *testing.T) {
		// Round 4 finding 3: the root go.mod links to .meta/go.mod inside the
		// root (a directory the walk skips). While .meta/ cannot be searched
		// the view stays; a dangling link or one resolving outside the root
		// withdraws it.
		reg := newPeerRegistry()
		appPW := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, appPW)
		root := t.TempDir()
		writeFiles(t, root, map[string]string{".meta/go.mod": "module example.org/engine\n", "natsclient/client.go": engineClientSrc})
		gomod := filepath.Join(root, "go.mod")
		link := func(target string) {
			_ = os.Remove(gomod)
			if err := os.Symlink(target, gomod); err != nil {
				t.Fatal(err)
			}
		}
		link(filepath.Join(".meta", "go.mod"))
		eng := newPeerPath(t, peerAuth, "engine", root)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		caller, target := subscribeVerbID(peerAuth), engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		linked := func() bool { return slices.Contains(callerCalls(t, ca, appPW, caller), target) }
		if !linked() {
			t.Fatal("the linked go.mod did not serve the caller")
		}
		meta := filepath.Join(root, ".meta")
		if err := os.Chmod(meta, 0o444); err != nil { // listable, not searchable
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(meta, 0o755) })
		if _, err := os.Stat(gomod); err == nil {
			t.Skip("the fixture could not refuse the go.mod lookup (running as root?)")
		}
		reindex(t, ce, eng)
		if err := os.Chmod(meta, 0o755); err != nil {
			t.Fatal(err)
		}
		if !linked() {
			t.Fatal("a go.mod lookup the OS refused withdrew the previous view")
		}
		link("missing.mod")
		reindex(t, ce, eng)
		if linked() {
			t.Fatal("a dangling go.mod link kept the view")
		}
		link(filepath.Join(".meta", "go.mod"))
		reindex(t, ce, eng)
		if !linked() {
			t.Fatal("restoring the link did not serve the caller again")
		}
		outside := t.TempDir()
		writeFiles(t, outside, map[string]string{"go.mod": "module example.org/engine\n"})
		link(filepath.Join(outside, "go.mod"))
		reindex(t, ce, eng)
		if linked() {
			t.Fatal("a go.mod link resolving outside the root kept the view")
		}
		link(filepath.Join(root, ".meta", "go.mod")) // absolute, and inside the root
		reindex(t, ce, eng)
		if !linked() {
			t.Fatal("an absolute go.mod link inside the root did not serve the caller")
		}
	})
}

// TestPeerConfirmedOwnership is review round 5 (record 7532004921, ruling
// 7532080306): a call is attributed to another checkout only on confirmed
// ownership evidence. Where a module or package cannot be read the call stays
// unresolved, and it resolves again once the evidence can be read.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerConfirmedOwnership(t *testing.T) {
	seedPeer := func(t *testing.T, reg *peerRegistry, files map[string]string) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "peer", root)
		seed(t, newPeerComponent(t, reg, peerAuth, pw), pw)
	}
	app := func(t *testing.T, reg *peerRegistry, files map[string]string) (*pathWatcher, *Component) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "app", root)
		return pw, newPeerComponent(t, reg, peerAuth, pw)
	}
	check := func(t *testing.T, how string, got, ids map[string][]string, want bool) {
		t.Helper()
		for fn, list := range ids {
			for _, id := range list {
				if slices.Contains(got[fn], id) != want {
					t.Errorf("%s: %s calls %v; want %s present=%v", how, fn, got[fn], id, want)
				}
			}
		}
	}

	t.Run("nested_module_supplying_the_import_stays_local", func(t *testing.T) {
		// api/ is the module example.org/one/api, which the caller reaches
		// through replace (from the root, and from tools/). A separate
		// checkout of example.org/one/api is indexed too; go list selects
		// the repository's own api/.
		for name, layout := range map[string]struct {
			files map[string]string
			use   string
		}{
			"root_caller": {map[string]string{
				"go.mod":     "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ./api\n",
				"api/go.mod": "module example.org/one/api\n", "api/api.go": apiSrc,
				"use/use.go": useAPISrc("example.org/one/api"),
			}, "use/use.go"},
			"tools_caller": {map[string]string{
				"go.mod": "module example.org/one\n", "api/go.mod": "module example.org/one/api\n", "api/api.go": apiSrc,
				"tools/go.mod":     "module example.org/one/tools\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => ../api\n",
				"tools/use/use.go": useAPISrc("example.org/one/api"),
			}, "tools/use/use.go"},
			// The same layouts as a go.work workspace, without replace.
			"root_caller_workspace": {map[string]string{
				"go.mod": "module example.org/one\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t./api\n)\n",
				"api/go.mod": "module example.org/one/api\n", "api/api.go": apiSrc,
				"use/use.go": useAPISrc("example.org/one/api"),
			}, "use/use.go"},
			"tools_caller_workspace": {map[string]string{
				"go.mod": "module example.org/one\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t./api\n\t./tools\n)\n",
				"api/go.mod": "module example.org/one/api\n", "api/api.go": apiSrc,
				"tools/go.mod": "module example.org/one/tools\n", "tools/use/use.go": useAPISrc("example.org/one/api"),
			}, "tools/use/use.go"},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one/api\n", "api.go": apiSrc})
				pw, c := app(t, reg, layout.files)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, layout.use)
				check(t, "full pass", full, apiCalls("peer", "api.go"), false)
				check(t, "watch parse", watch, apiCalls("peer", "api.go"), false)
			})
		}
	})

	t.Run("module_replaced_with_a_directory_stays_local", func(t *testing.T) {
		// The caller's go.mod replaces the imported module with a directory
		// of the repository, so go list selects that directory, while a
		// separate checkout of the module is indexed (graph review of
		// 2cb61b5). Without the replace, the import is the checkout's.
		for name, layout := range map[string]struct {
			gomod, noReplace string
			files            map[string]string
			imp, peerMod     string
		}{
			"major_version_nested_module": {
				"module example.org/one\n\nrequire example.org/one/api/v2 v2.0.0\n\nreplace example.org/one/api/v2 => ./api\n", "",
				map[string]string{"api/go.mod": "module example.org/one/api/v2\n", "api/api.go": apiSrc},
				"example.org/one/api/v2", "example.org/one/api/v2",
			},
			"unrelated_module_path": {
				"module example.org/one\n\nrequire example.org/sdk v0.0.0\n\nreplace example.org/sdk => ./third_party/sdk\n",
				"module example.org/one\n\nrequire example.org/sdk v0.0.0\n",
				map[string]string{"third_party/sdk/go.mod": "module example.org/sdk\n", "third_party/sdk/api/api.go": apiSrc},
				"example.org/sdk/api", "example.org/sdk",
			},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				peerRel := "api.go"
				peerFiles := map[string]string{"go.mod": "module " + layout.peerMod + "\n", "api.go": apiSrc}
				if layout.imp != layout.peerMod {
					peerRel = "api/api.go"
					peerFiles = map[string]string{"go.mod": "module " + layout.peerMod + "\n", "api/api.go": apiSrc}
				}
				seedPeer(t, reg, peerFiles)
				files := map[string]string{"go.mod": layout.gomod, "use/use.go": useAPISrc(layout.imp)}
				for k, v := range layout.files {
					files[k] = v
				}
				pw, c := app(t, reg, files)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass", full, apiCalls("peer", peerRel), false)
				check(t, "watch parse", watch, apiCalls("peer", peerRel), false)
				if layout.noReplace == "" {
					return
				}
				writeFiles(t, pw.root, map[string]string{"go.mod": layout.noReplace})
				full, watch = useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass without the replace", full, apiCalls("peer", peerRel), true)
				check(t, "watch parse without the replace", watch, apiCalls("peer", peerRel), true)
			})
		}
	})

	t.Run("unreadable_replace_directives_withhold_the_peer", func(t *testing.T) {
		// The caller's go.mod declares its module but does not parse as a
		// main module (an unknown directive the go command rejects), so its
		// replace directives are unknown and no peer is chosen.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/two\n", "api/api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{"go.mod": "module example.org/app\n\nfrobnicate example.org/two\n", "use/use.go": useAPISrc("example.org/two/api")})
		seed(t, c, pw)
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		check(t, "full pass", full, apiCalls("peer", "api/api.go"), false)
		check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), false)
		writeFiles(t, pw.root, map[string]string{"go.mod": "module example.org/app\n"})
		full, watch = useCallsBoth(t, c, pw, "use/use.go")
		check(t, "full pass once it parses", full, apiCalls("peer", "api/api.go"), true)
		check(t, "watch parse once it parses", watch, apiCalls("peer", "api/api.go"), true)
	})

	t.Run("failed_local_scan_withholds_the_peer_until_it_recovers", func(t *testing.T) {
		// Two checkouts of example.org/one each have api/. The caller's
		// api/api.go cannot be read, or does not parse, during its seed; it
		// is then restored with size and mtime unchanged.
		for name, broken := range map[string]func(t *testing.T, file string) (restore func()){
			"unreadable": func(t *testing.T, file string) func() {
				if err := os.Chmod(file, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(file, 0o644) })
				if _, err := os.ReadFile(file); err == nil {
					t.Skip("the fixture could not make a file unreadable (running as root?)")
				}
				return func() {
					if err := os.Chmod(file, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			},
			"invalid_then_repaired": func(t *testing.T, file string) func() {
				info, err := os.Stat(file)
				if err != nil {
					t.Fatal(err)
				}
				bad := strings.Replace(apiSrc, "func Run() {}", "func Run() {{", 1) // same length, does not parse
				if err := os.WriteFile(file, []byte(bad), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				return func() {
					if err := os.WriteFile(file, []byte(apiSrc), 0o644); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
						t.Fatal(err)
					}
				}
			},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc})
				pw, c := app(t, reg, map[string]string{
					"go.mod": "module example.org/one\n", "api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api"),
					"use/alias.go": "package use\n\nimport x \"example.org/one/api\"\n\nfunc A() {\n\tx.Run()\n}\n",
					"b/b.go":       "package b\n\ntype D struct{}\n\nfunc (d *D) Go() {}\n\nfunc NewD() *D { return nil }\n",
					"use/other.go": "package use\n\nimport (\n\t\"example.org/one/api\"\n\t\"example.org/one/b\"\n)\n\nvar _ = api.Run\n\nfunc O() {\n\tx := b.NewD()\n\tx.Go()\n}\n",
				})
				restore := broken(t, filepath.Join(pw.root, "api/api.go"))
				seed(t, c, pw)
				_, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "watch parse while broken", watch, apiCalls("peer", "api/api.go"), false)
				// A healthy local package in the same file still resolves.
				other := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "O", "use/other.go").ID
				goID := semsourceast.NewScopedCodeEntity(peerAuth, "golang", "app", semsourceast.TypeMethod, []string{"D"}, "Go", "b/b.go").ID
				if got := callerCalls(t, c, pw, other); !slices.Contains(got, goID) {
					t.Errorf("an import of unknown ownership unbound a healthy local package: O calls %v, want %s", got, goID)
				}
				aliased := semsourceast.NewCodeEntity(peerAuth, "golang", "app", semsourceast.TypeFunction, "A", "use/alias.go").ID
				if got := callerCalls(t, c, pw, aliased); slices.Contains(got, apiCalls("peer", "api/api.go")["F"][0]) {
					t.Errorf("an aliased import of unknown ownership linked to the other checkout: %v", got)
				}
				restore()
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass", full, apiCalls("peer", "api/api.go"), false)
				check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), false)
				check(t, "full pass", full, apiCalls("app", "api/api.go"), true)
			})
		}
	})

	t.Run("binding_settles_the_owner_before_the_name", func(t *testing.T) {
		// Warm on example.org/one, whose api/ declares package strings, the
		// caller's module becomes example.org/two (size and mtime kept). It
		// imports the standard library's strings and example.org/one/api,
		// which only the separate checkout declares, as package sdk.
		reg := newPeerRegistry()
		sdk := "package sdk\n\nfunc Run() {}\n\ntype Reader struct{}\n\nfunc (r *Reader) Len() int { return 0 }\n\nfunc NewReader(s string) *Reader { return nil }\n"
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": sdk})
		local := "package strings\n\ntype Reader struct{}\n\nfunc (r *Reader) Len() int { return 0 }\n\nfunc NewReader(s string) *Reader { return nil }\n"
		use := "package use\n\nimport (\n\t\"strings\"\n\n\t\"example.org/one/api\"\n)\n\n" +
			"func F() {\n\tsdk.Run()\n}\n\nfunc G() {\n\tr := strings.NewReader(\"\")\n\tr.Len()\n}\n\nfunc H(r *strings.Reader) {\n\tr.Len()\n}\n"
		pw, c := app(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": local, "use/use.go": use})
		seed(t, c, pw)
		renameModuleKeepingStat(t, pw.root, "module example.org/two\n")
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		rel := "api/api.go"
		run := semsourceast.NewCodeEntity(peerAuth, "golang", "peer", semsourceast.TypeFunction, "Run", rel).ID
		newReader := semsourceast.NewCodeEntity(peerAuth, "golang", "peer", semsourceast.TypeFunction, "NewReader", rel).ID
		length := semsourceast.NewScopedCodeEntity(peerAuth, "golang", "peer", semsourceast.TypeMethod, []string{"Reader"}, "Len", rel).ID
		for how, got := range map[string]map[string][]string{"full pass": full, "watch parse": watch} {
			check(t, how, got, map[string][]string{"F": {run}}, true)
			check(t, how, got, map[string][]string{"G": {newReader, length}, "H": {length}}, false)
		}
	})

	t.Run("producer_publishes_by_current_module_ownership", func(t *testing.T) {
		caller, target := subscribeVerbID(peerAuth), engineMethodID(peerAuth, "engine", "SubscribeForRequests", "natsclient/client.go")
		logSrc := "package natsclient\n\nimport \"fmt\"\n\nfunc logf() { fmt.Println() }\n"

		// The producer's first seed cannot read its root go.mod; after
		// permission returns, a reindex serves SubscribeForRequests.
		reg := newPeerRegistry()
		appPW := newPeerPath(t, peerAuth, "app", appRoot(t))
		ca := newPeerComponent(t, reg, peerAuth, appPW)
		root := engineRoot(t)
		writeFiles(t, root, map[string]string{"natsclient/log.go": logSrc})
		eng := newPeerPath(t, peerAuth, "engine", root)
		ce := newPeerComponent(t, reg, peerAuth, eng)
		gomod := filepath.Join(root, "go.mod")
		if err := os.Chmod(gomod, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(gomod, 0o644) })
		if _, err := os.ReadFile(gomod); err == nil {
			t.Skip("the fixture could not make go.mod unreadable (running as root?)")
		}
		seed(t, ce, eng)
		if err := os.Chmod(gomod, 0o644); err != nil {
			t.Fatal(err)
		}
		reindex(t, ce, eng)
		if got := callerCalls(t, ca, appPW, caller); !slices.Contains(got, target) {
			t.Fatalf("after recovery and a reindex the caller calls %v, want %s", got, target)
		}

		// natsclient/go.mod links to .meta/go.mod, an unrelated module.
		// While .meta/ cannot be searched, natsclient's ownership is unknown
		// and it is not published as part of example.org/engine.
		reg = newPeerRegistry()
		appPW = newPeerPath(t, peerAuth, "app", appRoot(t))
		ca = newPeerComponent(t, reg, peerAuth, appPW)
		root = engineRoot(t)
		writeFiles(t, root, map[string]string{"natsclient/log.go": logSrc, ".meta/go.mod": "module example.org/other\n"})
		if err := os.Symlink(filepath.Join("..", ".meta", "go.mod"), filepath.Join(root, "natsclient", "go.mod")); err != nil {
			t.Fatal(err)
		}
		eng = newPeerPath(t, peerAuth, "engine", root)
		ce = newPeerComponent(t, reg, peerAuth, eng)
		seed(t, ce, eng)
		if got := callerCalls(t, ca, appPW, caller); slices.Contains(got, target) {
			t.Fatalf("a nested module's method was served under example.org/engine: %v", got)
		}
		meta := filepath.Join(root, ".meta")
		if err := os.Chmod(meta, 0o444); err != nil { // listable, not searchable
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(meta, 0o755) })
		reindex(t, ce, eng)
		if got := callerCalls(t, ca, appPW, caller); slices.Contains(got, target) {
			t.Fatalf("a nested module of unknown ownership was served under example.org/engine: %v", got)
		}
	})
}

// TestPeerFailClosed is review round 6 (record 7533456156) under the judge's
// fail-closed narrowing (ruling 7533520338): a caller under a go.work, or whose
// own module replaces the import's module or a parent, gets neither another
// checkout's ID nor a caller-repository ID guessed from the import path, on a
// full pass and a watch parse, for a function, a constructor and a method; a
// package the indexer cannot inspect withholds the link until it can.
//
// spec: code-call-graph / Go calls into another indexed repository resolve to that repository's admitted entity
func TestPeerFailClosed(t *testing.T) {
	seedPeer := func(t *testing.T, reg *peerRegistry, files map[string]string) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "peer", root)
		seed(t, newPeerComponent(t, reg, peerAuth, pw), pw)
	}
	app := func(t *testing.T, reg *peerRegistry, files map[string]string) (*pathWatcher, *Component) {
		t.Helper()
		root := t.TempDir()
		writeFiles(t, root, files)
		pw := newPeerPath(t, peerAuth, "app", root)
		return pw, newPeerComponent(t, reg, peerAuth, pw)
	}
	check := func(t *testing.T, how string, got, ids map[string][]string, want bool) {
		t.Helper()
		for fn, list := range ids {
			for _, id := range list {
				if slices.Contains(got[fn], id) != want {
					t.Errorf("%s: %s calls %v; want %s present=%v", how, fn, got[fn], id, want)
				}
			}
		}
	}

	t.Run("replace_of_the_import_gives_neither_the_peer_nor_the_decoy", func(t *testing.T) {
		// api/ is a nested module the import path alone suggests, declaring an
		// unrelated path (example.org/tools) or the import's own path; the
		// caller's go.mod replaces example.org/one/api with the indexed
		// sibling, or with an in-repo fork (graph review of 161d996).
		for name, tc := range map[string]struct{ replace, nested string }{
			"sibling":                    {"../peer", "example.org/tools"},
			"in_repo_fork":               {"./fork", "example.org/tools"},
			"sibling_matching_path":      {"../peer", "example.org/one/api"},
			"in_repo_fork_matching_path": {"./fork", "example.org/one/api"},
		} {
			replace := tc.replace
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one/api\n", "api.go": apiSrc})
				pw, c := app(t, reg, map[string]string{
					"go.mod":       "module example.org/one\n\nrequire example.org/one/api v0.0.0\n\nreplace example.org/one/api => " + replace + "\n",
					"api/go.mod":   "module " + tc.nested + "\n",
					"api/decoy.go": apiSrc,
					"fork/go.mod":  "module example.org/one/api\n", "fork/api.go": apiSrc,
					"use/use.go": useAPISrc("example.org/one/api"),
				})
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				for how, got := range map[string]map[string][]string{"full pass": full, "watch parse": watch} {
					check(t, how, got, apiCalls("peer", "api.go"), false)
					check(t, how, got, apiCalls("app", "api/decoy.go"), false)
				}
			})
		}
	})

	t.Run("workspace_or_covering_replace_withholds_the_peer", func(t *testing.T) {
		// The caller example.org/consumer imports example.org/sdk/api, which a
		// separate checkout serves; each layout makes the go command select
		// another directory, or may.
		sdk := map[string]string{"third_party/sdk/go.mod": "module example.org/sdk\n", "third_party/sdk/api/api.go": apiSrc}
		for name, layout := range map[string]map[string]string{
			"workspace_use":     {"go.mod": "module example.org/consumer\n", "go.work": "go 1.26\n\nuse (\n\t.\n\t./third_party/sdk\n)\n"},
			"workspace_replace": {"go.mod": "module example.org/consumer\n", "go.work": "go 1.26\n\nuse .\n\nreplace example.org/sdk => ./third_party/sdk\n"},
			"version_scoped":    {"go.mod": "module example.org/consumer\n\nrequire example.org/sdk v1.2.0\n\nreplace example.org/sdk v1.0.0 => ./third_party/sdk\n"},
			"module_to_module":  {"go.mod": "module example.org/consumer\n\nrequire example.org/sdk v1.2.0\n\nreplace example.org/sdk => example.org/fork v1.0.0\n"},
			"parent_path":       {"go.mod": "module example.org/consumer\n\nreplace example.org => ./vendored\n"},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/sdk\n", "api/api.go": apiSrc})
				files := map[string]string{"use/use.go": useAPISrc("example.org/sdk/api")}
				for _, m := range []map[string]string{sdk, layout} {
					for k, v := range m {
						files[k] = v
					}
				}
				pw, c := app(t, reg, files)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass", full, apiCalls("peer", "api/api.go"), false)
				check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), false)
			})
		}
	})

	t.Run("covered_import_with_a_stale_module_cache_stays_unresolved", func(t *testing.T) {
		// Warm on example.org/one, the caller's module becomes example.org/two
		// (size and mtime kept) while its go.mod still replaces
		// example.org/one/api. The module cache still maps the import to the
		// caller's api/, which the go command would not select: neither the
		// function, the constructor's result nor the method resolves there.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/elsewhere\n", "x/x.go": "package x\n\nfunc X() {}\n"})
		pw, c := app(t, reg, map[string]string{
			"go.mod":     "module example.org/one\n\nreplace example.org/one/api => ./x\n",
			"api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api"),
		})
		seed(t, c, pw)
		renameModuleKeepingStat(t, pw.root, "module example.org/two\n\nreplace example.org/one/api => ./x\n")
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		check(t, "full pass", full, apiCalls("app", "api/api.go"), false)
		check(t, "watch parse", watch, apiCalls("app", "api/api.go"), false)
	})

	t.Run("own_module_package_still_resolves_under_a_workspace", func(t *testing.T) {
		// Positive control: a package directly in the caller's own module is
		// read from the main module whatever go.work says, so the caller's
		// function, constructor and method calls into it still resolve.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/elsewhere\n", "x/x.go": "package x\n\nfunc X() {}\n"})
		pw, c := app(t, reg, map[string]string{
			"go.mod": "module example.org/one\n", "go.work": "go 1.26\n\nuse .\n",
			"api/api.go": apiSrc, "use/use.go": useAPISrc("example.org/one/api"),
		})
		seed(t, c, pw)
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		check(t, "full pass", full, apiCalls("app", "api/api.go"), true)
		check(t, "watch parse", watch, apiCalls("app", "api/api.go"), true)
	})

	t.Run("linked_source_root_under_a_physical_workspace_withholds_the_peer", func(t *testing.T) {
		// The source is configured as aliases/app, a link to workspace/app,
		// and workspace/go.work selects ./app and ./sdk: the go command builds
		// the caller against workspace/sdk. A separate checkout of
		// example.org/sdk is indexed too. Without the go.work, the linked root
		// alone withholds nothing (round-7 ruling 7534523549).
		for name, withWork := range map[string]bool{"workspace": true, "no_workspace": false} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/sdk\n", "api/api.go": apiSrc})
				base := t.TempDir()
				files := map[string]string{
					"workspace/app/go.mod":     "module example.org/app\n",
					"workspace/app/use/use.go": useAPISrc("example.org/sdk/api"),
					"workspace/sdk/go.mod":     "module example.org/sdk\n",
					"workspace/sdk/api/api.go": apiSrc,
				}
				if withWork {
					files["workspace/go.work"] = "go 1.26\n\nuse (\n\t./app\n\t./sdk\n)\n"
				}
				writeFiles(t, base, files)
				if err := os.MkdirAll(filepath.Join(base, "aliases"), 0o755); err != nil {
					t.Fatal(err)
				}
				root := filepath.Join(base, "aliases", "app")
				if err := os.Symlink(filepath.Join("..", "workspace", "app"), root); err != nil {
					t.Fatal(err)
				}
				pw := newPeerPath(t, peerAuth, "app", root)
				c := newPeerComponent(t, reg, peerAuth, pw)
				seed(t, c, pw)
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass", full, apiCalls("peer", "api/api.go"), !withWork)
				check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), !withWork)
			})
		}
	})

	t.Run("unrelated_replace_leaves_the_import_linked", func(t *testing.T) {
		// Positive control: a replace of another module path, and of a path
		// that only shares a prefix without a slash, leaves example.org/sdk/api
		// linked to its unique peer.
		reg := newPeerRegistry()
		seedPeer(t, reg, map[string]string{"go.mod": "module example.org/sdk\n", "api/api.go": apiSrc})
		pw, c := app(t, reg, map[string]string{
			"go.mod":     "module example.org/consumer\n\nreplace example.org/other => ./other\n\nreplace example.org/sd => ./sd\n",
			"use/use.go": useAPISrc("example.org/sdk/api"),
		})
		seed(t, c, pw)
		full, watch := useCallsBoth(t, c, pw, "use/use.go")
		check(t, "full pass", full, apiCalls("peer", "api/api.go"), true)
		check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), true)
	})

	t.Run("unreadable_in_root_link_withholds_until_it_recovers", func(t *testing.T) {
		// Two checkouts of example.org/one. The caller's api/api.go (or its
		// api/ directory) links into .meta/; while .meta/ cannot be searched
		// no peer is chosen, and restoring access, with no source edit,
		// resolves the caller's own declarations again.
		for name, linked := range map[string]struct{ link, target string }{
			"file":      {"api/api.go", "../.meta/api.go"},
			"directory": {"api", ".meta/api"},
		} {
			t.Run(name, func(t *testing.T) {
				reg := newPeerRegistry()
				seedPeer(t, reg, map[string]string{"go.mod": "module example.org/one\n", "api/api.go": apiSrc})
				files := map[string]string{"go.mod": "module example.org/one\n", "use/use.go": useAPISrc("example.org/one/api")}
				if name == "file" {
					files[".meta/api.go"] = apiSrc
				} else {
					files[".meta/api/api.go"] = apiSrc
				}
				pw, c := app(t, reg, files)
				if err := os.MkdirAll(filepath.Dir(filepath.Join(pw.root, linked.link)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(linked.target, filepath.Join(pw.root, linked.link)); err != nil {
					t.Fatal(err)
				}
				seed(t, c, pw)
				meta := filepath.Join(pw.root, ".meta")
				if err := os.Chmod(meta, 0o444); err != nil { // listable, not searchable
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(meta, 0o755) })
				if _, err := os.Stat(filepath.Join(pw.root, "api", "api.go")); err == nil {
					t.Skip("the fixture could not refuse the lookup (running as root?)")
				}
				full, watch := useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass while unreadable", full, apiCalls("peer", "api/api.go"), false)
				check(t, "watch parse while unreadable", watch, apiCalls("peer", "api/api.go"), false)
				if err := os.Chmod(meta, 0o755); err != nil {
					t.Fatal(err)
				}
				full, watch = useCallsBoth(t, c, pw, "use/use.go")
				check(t, "full pass", full, apiCalls("peer", "api/api.go"), false)
				check(t, "watch parse", watch, apiCalls("peer", "api/api.go"), false)
				check(t, "full pass", full, map[string][]string{"F": apiCalls("app", "api/api.go")["F"]}, true)
			})
		}
	})
}
