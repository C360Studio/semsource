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
