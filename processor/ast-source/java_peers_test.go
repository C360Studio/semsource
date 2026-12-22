package astsource

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/java"
)

// Java fixtures for the registry's second language (#682). Each compiles with
// javac 21: B on its own, A against B.
const (
	javaBlockRel = "src/main/java/org/b/data/Block.java"
	javaBlockSrc = "package org.b.data;\npublic class Block { public double get(int i) { return 0; } }\n"
	javaUseRel   = "src/main/java/app/Use.java"
	javaUseSrc   = "package app;\nimport org.b.data.Block;\nclass Use { void use(Block b) { b.get(0); } }\n"
	javaGetExt   = "external:org.b.data.Block.get"
)

// newLangPath is one watch path with a parser per language, as a repo source
// declaring those languages builds it.
func newLangPath(t *testing.T, system, root string, langs ...string) *pathWatcher {
	t.Helper()
	pw := &pathWatcher{
		root: root, scopedSystem: system, owner: "ast-source",
		config:   WatchPathConfig{Org: peerAuth.Org, Project: system},
		parsers:  map[string]semsourceast.FileParser{},
		routes:   map[string]string{},
		excludes: map[string]bool{},
	}
	for _, lang := range langs {
		parser, err := semsourceast.DefaultRegistry.CreateParser(lang, peerAuth, system, root)
		if err != nil {
			t.Fatal(err)
		}
		pw.parsers[lang] = parser
		pw.routes["."+map[string]string{"go": "go", "java": "java"}[lang]] = lang
	}
	return pw
}

func javaRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, files)
	return root
}

// entityID is the ID a fresh parse of rel in root, under system, gives the
// entity named name: what that path publishes for it.
func entityID(t *testing.T, system, root, rel, name string) string {
	t.Helper()
	p := java.NewParser(peerAuth, system, root)
	res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entities {
		if e.Name == name {
			return e.ID
		}
	}
	t.Fatalf("no %s in %s", name, rel)
	return ""
}

// TestJavaPeerViews: B's Java view links A's call whether B is indexed before
// A or after it (at A's next sweep, or by a Java-only frozen A's re-link); B
// stopped stops linking at A's next sweep while a frozen A keeps its snapshot;
// a mixed B adding Java after Go wakes a frozen Java reader; a .java watch
// parse reads the registry. Run with -race.
//
// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestJavaPeerViews(t *testing.T) {
	bFiles := map[string]string{javaBlockRel: javaBlockSrc}
	aFiles := map[string]string{javaUseRel: javaUseSrc}
	ids := func(t *testing.T, aRoot, bRoot string) (caller, target string) {
		return entityID(t, "app", aRoot, javaUseRel, "use"), entityID(t, "lib", bRoot, javaBlockRel, "get")
	}

	t.Run("B first", func(t *testing.T) {
		f := newRelinkFixture(t)
		aRoot, bRoot := javaRoot(t, aFiles), javaRoot(t, bFiles)
		a, b := newLangPath(t, "app", aRoot, "java"), newLangPath(t, "lib", bRoot, "java")
		ca, client := f.component(a)
		cb, _ := f.component(b)
		caller, target := ids(t, aRoot, bRoot)
		seed(t, cb, b)
		seed(t, ca, a)
		f.wait(ca)
		if got := lastCalls(t, client, caller); !slices.Equal(got, []any{target}) {
			t.Fatalf("A calls %v, want [%s]", got, target)
		}
	})

	t.Run("B after A, swept; B stopped", func(t *testing.T) {
		f := newRelinkFixture(t)
		aRoot, bRoot := javaRoot(t, aFiles), javaRoot(t, bFiles)
		a, b := newLangPath(t, "app", aRoot, "java"), newLangPath(t, "lib", bRoot, "java")
		ca, _ := f.component(a)
		ca.config.IndexInterval = "1m" // swept, not frozen
		cb, _ := f.component(b)
		caller, target := ids(t, aRoot, bRoot)
		seed(t, ca, a)
		if got := callerCalls(t, ca, a, caller); !slices.Equal(got, []string{javaGetExt}) {
			t.Fatalf("before B: A calls %v, want the marker", got)
		}
		seed(t, cb, b)
		if got := callerCalls(t, ca, a, caller); !slices.Equal(got, []string{target}) {
			t.Fatalf("after B: A's next pass calls %v, want [%s]", got, target)
		}
		f.reg.close(cb)
		if got := callerCalls(t, ca, a, caller); !slices.Equal(got, []string{javaGetExt}) {
			t.Fatalf("B stopped: A's next pass calls %v, want the marker", got)
		}
	})

	t.Run("Java-only frozen A before B re-links; B stopped keeps the snapshot", func(t *testing.T) {
		f := newRelinkFixture(t)
		aRoot, bRoot := javaRoot(t, aFiles), javaRoot(t, bFiles)
		a, b := newLangPath(t, "app", aRoot, "java"), newLangPath(t, "lib", bRoot, "java")
		ca, client := f.component(a)
		cb, _ := f.component(b)
		caller, target := ids(t, aRoot, bRoot)
		walks := countWalks(a, "Use.java")
		seed(t, ca, a)
		seed(t, cb, b)
		f.finishSeed(cb)
		f.wait(ca)
		if got := lastCalls(t, client, caller); !slices.Equal(got, []any{javaGetExt}) {
			t.Fatalf("fixture: seeded A calls %v", got)
		}
		f.finishSeed(ca)
		if got := lastCalls(t, client, caller); !slices.Equal(got, []any{target}) {
			t.Fatalf("after the re-link A calls %v, want [%s]", got, target)
		}
		if n := walks.Load(); n != 2 {
			t.Fatalf("A walks = %d, want 2 (seed and one re-link)", n)
		}
		before := msgCount(client)
		f.reg.close(cb)
		ca.relinkMissedPeers()
		f.wait(ca)
		if msgCount(client) != before || !slices.Equal(lastCalls(t, client, caller), []any{target}) {
			t.Fatalf("a frozen A changed after B stopped: %v", lastCalls(t, client, caller))
		}
	})

	t.Run("mixed B adds Java after Go", func(t *testing.T) {
		f := newRelinkFixture(t)
		aRoot := javaRoot(t, aFiles)
		bRoot := javaRoot(t, map[string]string{"go.mod": "module example.org/lib\n", "x/x.go": "package x\n\nfunc X() {}\n"})
		a, b := newLangPath(t, "app", aRoot, "java"), newLangPath(t, "lib", bRoot, "go", "java")
		ca, client := f.component(a)
		cb, _ := f.component(b)
		seed(t, cb, b)
		f.finishSeed(cb)
		seed(t, ca, a) // reads B's Go view, no Java view yet
		f.finishSeed(ca)
		f.wait(cb) // A's own first view woke B, a frozen Java reader too
		caller := entityID(t, "app", aRoot, javaUseRel, "use")
		if got := lastCalls(t, client, caller); !slices.Equal(got, []any{javaGetExt}) {
			t.Fatalf("fixture: A calls %v before B has Java", got)
		}
		f.reg.mu.RLock()
		sawGo := f.reg.reads[a].saw[peerKey{pw: b}]
		f.reg.mu.RUnlock()
		if !sawGo {
			t.Fatal("fixture: A's read did not see B's Go view")
		}
		writeFiles(t, bRoot, bFiles)
		reindex(t, cb, b) // B's first Java view
		f.wait(ca)
		target := entityID(t, "lib", bRoot, javaBlockRel, "get")
		if got := lastCalls(t, client, caller); !slices.Equal(got, []any{target}) {
			t.Fatalf("after B's first Java view A calls %v, want [%s]", got, target)
		}
	})

	t.Run("a .java watch parse reads the registry", func(t *testing.T) {
		f := newRelinkFixture(t)
		aRoot, bRoot := javaRoot(t, aFiles), javaRoot(t, bFiles)
		a, b := newLangPath(t, "app", aRoot, "java"), newLangPath(t, "lib", bRoot, "java")
		ca, _ := f.component(a)
		cb, _ := f.component(b)
		caller, target := ids(t, aRoot, bRoot)
		seed(t, cb, b)
		res, err := ca.parseFileWithWatcher(testCtx(t), a, filepath.Join(aRoot, javaUseRel))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range res.Entities {
			if e.ID == caller && !slices.Equal(e.Calls, []string{target}) {
				t.Fatalf("watch parse calls %v, want [%s]", e.Calls, target)
			}
		}
	})
}

// TestJavaPeerRegistryLanguages: a path's Go and Java views register apart:
// withdrawing one keeps the other (a vanished go.mod included), a refused pass
// keeps the previous Java view, stop removes both and refuses a late install,
// and a first view wakes only frozen readers of its language that missed it.
// Run with -race.
//
// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestJavaPeerRegistryLanguages(t *testing.T) {
	t.Run("withdraw one keeps the other; vanished go.mod", func(t *testing.T) {
		f := newRelinkFixture(t)
		bRoot := javaRoot(t, map[string]string{"go.mod": "module example.org/lib\n", "x/x.go": "package x\n\nfunc X() {}\n",
			javaBlockRel: javaBlockSrc})
		b := newLangPath(t, "lib", bRoot, "go", "java")
		cb, _ := f.component(b)
		seed(t, cb, b)
		reg := f.reg.paths[peerAuth][b]
		if reg.view == nil || reg.java == nil {
			t.Fatalf("fixture: views go=%v java=%v", reg.view != nil, reg.java != nil)
		}
		if err := os.Remove(filepath.Join(bRoot, "go.mod")); err != nil {
			t.Fatal(err)
		}
		reindex(t, cb, b)
		reg = f.reg.paths[peerAuth][b]
		if reg.view != nil || reg.java == nil {
			t.Fatalf("after go.mod vanished: go=%v java=%v, want only Java", reg.view != nil, reg.java != nil)
		}
		f.reg.withdrawJava(peerAuth, b)
		if _, ok := f.reg.paths[peerAuth][b]; ok {
			t.Fatal("a path with no view stays registered")
		}
	})

	t.Run("a refused pass keeps the previous Java view", func(t *testing.T) {
		f := newRelinkFixture(t)
		bRoot := javaRoot(t, map[string]string{javaBlockRel: javaBlockSrc})
		b := newLangPath(t, "lib", bRoot, "java")
		cb, _ := f.component(b)
		seed(t, cb, b)
		was := f.reg.paths[peerAuth][b].java
		cb.installJavaView(b, nil, false)
		if f.reg.paths[peerAuth][b].java != was {
			t.Fatal("a refused pass replaced the Java view")
		}
	})

	t.Run("stop removes both and refuses a late install", func(t *testing.T) {
		f := newRelinkFixture(t)
		bRoot := javaRoot(t, map[string]string{"go.mod": "module example.org/lib\n", "x/x.go": "package x\n\nfunc X() {}\n",
			javaBlockRel: javaBlockSrc})
		b := newLangPath(t, "lib", bRoot, "go", "java")
		cb, _ := f.component(b)
		seed(t, cb, b)
		java := f.reg.paths[peerAuth][b].java
		f.reg.close(cb)
		if _, ok := f.reg.paths[peerAuth][b]; ok {
			t.Fatal("stop left a registration")
		}
		f.reg.installJava(peerAuth, cb, b, java)
		if _, ok := f.reg.paths[peerAuth][b]; ok {
			t.Fatal("a late Java install after stop registered")
		}
	})

	t.Run("a first view wakes only interested readers that missed it", func(t *testing.T) {
		reg := newPeerRegistry()
		owner := &Component{}
		goReader, javaReader, sawJava, peer := &pathWatcher{}, &pathWatcher{}, &pathWatcher{}, &pathWatcher{}
		reg.install(peerAuth, owner, peer, nil) // B's Go view first (content not read)
		reg.readBoth(peerAuth, goReader, owner, peerLangs{goLang: true})
		reg.readBoth(peerAuth, javaReader, owner, peerLangs{java: true})
		reg.installJava(peerAuth, owner, peer, &java.View{})
		reg.readBoth(peerAuth, sawJava, owner, peerLangs{goLang: true, java: true})
		if goReader.relinkOwed.Load() {
			t.Error("B's Java view woke a Go-only reader")
		}
		if !javaReader.relinkOwed.Load() {
			t.Error("B's first Java view did not wake a Java reader that missed it")
		}
		javaReader.relinkOwed.Store(false)
		reg.installJava(peerAuth, owner, peer, &java.View{}) // a refresh, not an arrival
		if javaReader.relinkOwed.Load() || sawJava.relinkOwed.Load() {
			t.Error("a refreshed Java view woke a reader")
		}
	})
}

// TestJavaOnlyMixedFrozenGuard: a mixed frozen A keeps the Go input check: a
// go.mod that changed after the seed refuses its re-link even though every
// parsed file is unchanged; a Java-only A has no Go record and re-links.
//
// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestJavaOnlyMixedFrozenGuard(t *testing.T) {
	f := newRelinkFixture(t)
	aRoot := javaRoot(t, map[string]string{"go.mod": "module example.org/app\n", "y/y.go": "package y\n\nfunc Y() {}\n",
		javaUseRel: javaUseSrc})
	bRoot := javaRoot(t, map[string]string{javaBlockRel: javaBlockSrc})
	a, b := newLangPath(t, "app", aRoot, "go", "java"), newLangPath(t, "lib", bRoot, "java")
	ca, client := f.component(a)
	cb, _ := f.component(b)
	caller := entityID(t, "app", aRoot, javaUseRel, "use")
	seed(t, ca, a)
	writeFiles(t, aRoot, map[string]string{"go.mod": "module example.org/renamed\n"})
	seed(t, cb, b)
	f.finishSeed(cb)
	f.finishSeed(ca)
	if got := lastCalls(t, client, caller); !slices.Equal(got, []any{javaGetExt}) {
		t.Fatalf("a mixed A whose go.mod changed re-linked: calls %v", got)
	}

	// Only the Go input check refuses a mixed A whose Go record is missing:
	// its files, failures and type-check inputs are all unchanged.
	f2 := newRelinkFixture(t)
	a2Root := javaRoot(t, map[string]string{"go.mod": "module example.org/app\n", "y/y.go": "package y\n\nfunc Y() {}\n",
		javaUseRel: javaUseSrc})
	b2Root := javaRoot(t, map[string]string{javaBlockRel: javaBlockSrc})
	a2, b2 := newLangPath(t, "app", a2Root, "go", "java"), newLangPath(t, "lib", b2Root, "java")
	ca2, client2 := f2.component(a2)
	cb2, _ := f2.component(b2)
	seed(t, ca2, a2)
	a2.seedInputs = nil
	seed(t, cb2, b2)
	f2.finishSeed(cb2)
	f2.finishSeed(ca2)
	if got := lastCalls(t, client2, caller); !slices.Equal(got, []any{javaGetExt}) {
		t.Fatalf("a mixed A with no Go record re-linked: calls %v", got)
	}
}

// TestJavaPeerRegistryConcurrent: installs, withdrawals and reads of both
// languages from many goroutines leave a consistent table; run with -race,
// which is what checks the locking.
//
// spec: code-call-graph / Java calls into another indexed repository resolve to that repository's admitted entity
func TestJavaPeerRegistryConcurrent(t *testing.T) {
	reg := newPeerRegistry()
	owner := &Component{}
	paths := []*pathWatcher{{}, {}, {}, {}}
	view := &java.View{Types: map[string]*java.PeerType{"org.b.Block": {}}}
	var wg sync.WaitGroup
	for i, pw := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				reg.installJava(peerAuth, owner, pw, view)
				reg.install(peerAuth, owner, pw, nil)
				_, lookup := reg.readBoth(peerAuth, paths[(i+1)%len(paths)], owner, peerLangs{goLang: true, java: true})
				if lookup != nil {
					_ = lookup("org.b.Block")
				}
				reg.withdraw(peerAuth, pw)
				reg.withdrawJava(peerAuth, pw)
			}
			reg.installJava(peerAuth, owner, pw, view)
		}()
	}
	wg.Wait()
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	for _, pw := range paths {
		if r := reg.paths[peerAuth][pw]; r.java != view || r.view != nil {
			t.Fatalf("final registration: java=%v go=%v, want only the Java view", r.java != nil, r.view != nil)
		}
	}
}
