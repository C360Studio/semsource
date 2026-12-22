package astsource

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/ast/java"
)

// peerViewer is implemented by parsers that publish a view of the declarations
// a pass admitted and resolve calls against other paths' views (Go;
// go-cross-repository-call-edges D1, D2).
type peerViewer interface {
	SetPeers(lookup golang.PeerLookup, rootModule string)
	BuildView(results []*semsourceast.ParseResult, rootModule string) *golang.View
}

// javaPeerViewer is the Java parser's side of the same registry
// (java-cross-repository-calls D1, D2).
type javaPeerViewer interface {
	SetPeers(lookup java.PeerLookup)
	BuildView(results []*semsourceast.ParseResult) *java.View
}

// passPeers is what one pass, or one watch parse, of pw resolves
// cross-repository calls with: one registry read (D2) and the module path its
// root go.mod declares, read once and uncached (R2-A). A root go.mod that
// exists and cannot be read sets err: no peer edge, and the pass installs no
// view. inputs is the walk's record of the module, workspace and package
// state its parses read, kept only for a frozen path
// (one-shot-relationship-links D2).
type passPeers struct {
	lookup golang.PeerLookup
	java   java.PeerLookup // other paths' Java views (java-cross-repository-calls D2)
	root   string
	err    error
	inputs *golang.InputRecord
}

// peerRegistry is the process-wide table of Go declaration views, by effective
// authority. A registration is identified by its path watcher, which lives as
// long as the path it watches; a replacement component has distinct watchers.
// Views are immutable, so a reader holds no lock while it resolves (D2).
type peerRegistry struct {
	mu    sync.RWMutex
	paths map[entityid.Authority]map[*pathWatcher]peerRegistration
	// reads holds, per path, which registrations its last read saw, so a
	// registration added later marks the paths that missed it
	// (one-shot-relationship-links D1).
	reads map[*pathWatcher]peerRead
}

// peerRead is one path's last registry read: what it saw, and which
// languages it resolves, so only an arrival of one of those wakes it
// (java-cross-repository-calls D2).
type peerRead struct {
	authority entityid.Authority
	owner     *Component
	saw       map[peerKey]bool
	langs     peerLangs
}

// peerLangs is which languages a reading path resolves calls of.
type peerLangs struct{ goLang, java bool }

func (l peerLangs) wants(key peerKey) bool {
	if key.java {
		return l.java
	}
	return l.goLang
}

// peerKey names one language's registration of a path: each language's
// first view is an arrival a reader may have missed.
type peerKey struct {
	pw   *pathWatcher
	java bool
}

// peerRegistration is a path's current views: view (Go) and java, either nil
// when that language has none.
type peerRegistration struct {
	owner *Component
	view  *golang.View
	java  *java.View
}

func newPeerRegistry() *peerRegistry {
	return &peerRegistry{
		paths: make(map[entityid.Authority]map[*pathWatcher]peerRegistration),
		reads: make(map[*pathWatcher]peerRead),
	}
}

// processPeers is the registry every AST source of this process shares, so a
// repository indexed by one source links to one indexed by another.
var processPeers = newPeerRegistry()

// install makes view pw's current view, replacing its previous one, unless
// owner has stopped. A registration pw adds (its first view) marks every other
// running path whose last read did not see it as owing a re-link, and starts
// those paths' owners' re-link (one-shot-relationship-links D1).
func (r *peerRegistry) install(authority entityid.Authority, owner *Component, pw *pathWatcher, view *golang.View) {
	r.set(authority, owner, peerKey{pw: pw}, func(reg *peerRegistration) { reg.view = view })
}

// installJava is install for pw's Java view.
func (r *peerRegistry) installJava(authority entityid.Authority, owner *Component, pw *pathWatcher, view *java.View) {
	r.set(authority, owner, peerKey{pw: pw, java: true}, func(reg *peerRegistration) { reg.java = view })
}

// set replaces one language's view of key.pw through fill.
func (r *peerRegistry) set(authority entityid.Authority, owner *Component, key peerKey, fill func(*peerRegistration)) {
	pw := key.pw
	r.mu.Lock()
	if owner.peersClosed {
		r.mu.Unlock()
		return
	}
	regs := r.paths[authority]
	if regs == nil {
		regs = make(map[*pathWatcher]peerRegistration)
		r.paths[authority] = regs
	}
	reg, ok := regs[pw]
	known := ok && reg.has(key.java)
	reg.owner = owner
	fill(&reg)
	regs[pw] = reg
	if !known {
		var owed []*Component
		for reader, read := range r.reads {
			if reader != pw && read.authority == authority && read.langs.wants(key) && !read.saw[key] {
				reader.relinkOwed.Store(true)
				if !slices.Contains(owed, read.owner) {
					owed = append(owed, read.owner)
				}
			}
		}
		// Under the lock close takes, so no stopped owner is admitted a
		// worker after its join (review round 1 finding 5). startRelink takes
		// no registry lock.
		for _, c := range owed {
			c.startRelink()
		}
	}
	r.mu.Unlock()
}

// admit runs fn under the registry lock unless owner has stopped, so work fn
// starts is admitted before close or never.
func (r *peerRegistry) admit(owner *Component, fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !owner.peersClosed {
		fn()
	}
}

// has reports whether reg holds a view of that language.
func (reg peerRegistration) has(isJava bool) bool {
	if isJava {
		return reg.java != nil
	}
	return reg.view != nil
}

// withdraw removes pw's Go view: its root no longer declares a module.
func (r *peerRegistry) withdraw(authority entityid.Authority, pw *pathWatcher) {
	r.clear(authority, peerKey{pw: pw})
}

// withdrawJava removes pw's Java view: its pass parsed no Java file.
func (r *peerRegistry) withdrawJava(authority entityid.Authority, pw *pathWatcher) {
	r.clear(authority, peerKey{pw: pw, java: true})
}

func (r *peerRegistry) clear(authority entityid.Authority, key peerKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	reg, ok := r.paths[authority][key.pw]
	if !ok {
		return
	}
	if key.java {
		reg.java = nil
	} else {
		reg.view = nil
	}
	if reg.view == nil && reg.java == nil {
		delete(r.paths[authority], key.pw)
		return
	}
	r.paths[authority][key.pw] = reg
}

// open lets owner install again (a Start after a Stop).
func (r *peerRegistry) open(owner *Component) {
	r.mu.Lock()
	defer r.mu.Unlock()
	owner.peersClosed = false
}

// close removes every registration of owner's path watchers and refuses its
// later installs, so a pass still finishing after Stop cannot re-register.
func (r *peerRegistry) close(owner *Component) {
	r.mu.Lock()
	defer r.mu.Unlock()
	owner.peersClosed = true
	for _, regs := range r.paths {
		for pw, reg := range regs {
			if reg.owner == owner {
				delete(regs, pw)
			}
		}
	}
	for pw, read := range r.reads {
		if read.owner == owner {
			delete(r.reads, pw)
		}
	}
}

// lookup takes one synchronized snapshot of the views in authority, excluding
// only self's registration: every other path, a sibling of the same component
// included, takes part in the unique-owner check. An import path is served by
// a view whose module path equals it or is a slash-delimited prefix of it, and
// only when exactly one view matches.
func (r *peerRegistry) lookup(authority entityid.Authority, self *pathWatcher) golang.PeerLookup {
	return r.read(authority, self, nil)
}

// read is lookup that, for a reader owner, records which registrations it
// saw, under the same lock install marks with; without one it only reads.
func (r *peerRegistry) read(authority entityid.Authority, self *pathWatcher, owner *Component) golang.PeerLookup {
	lookup, _ := r.readBoth(authority, self, owner, peerLangs{goLang: true})
	return lookup
}

// readBoth is read for both languages from one snapshot, recording for a
// reader owner the languages self resolves.
func (r *peerRegistry) readBoth(authority entityid.Authority, self *pathWatcher, owner *Component, langs peerLangs) (golang.PeerLookup, java.PeerLookup) {
	var views []*golang.View
	var javaViews []*java.View
	take := func(reg peerRegistration) {
		if reg.view != nil {
			views = append(views, reg.view)
		}
		if reg.java != nil {
			javaViews = append(javaViews, reg.java)
		}
	}
	if owner == nil {
		r.mu.RLock()
		for pw, reg := range r.paths[authority] {
			if pw != self {
				take(reg)
			}
		}
		r.mu.RUnlock()
	} else {
		r.mu.Lock()
		saw := make(map[peerKey]bool)
		for pw, reg := range r.paths[authority] {
			if pw != self {
				take(reg)
				saw[peerKey{pw: pw}] = reg.view != nil
				saw[peerKey{pw: pw, java: true}] = reg.java != nil
			}
		}
		if !owner.peersClosed { // a walk still reading at Stop registers nothing
			r.reads[self] = peerRead{authority: authority, owner: owner, saw: saw, langs: langs}
		}
		r.mu.Unlock()
	}
	return goLookup(views), java.Lookup(javaViews)
}

// goLookup serves an import path from the one view whose module path claims it.
func goLookup(views []*golang.View) golang.PeerLookup {
	if len(views) == 0 {
		return nil
	}
	// shortcut: claimants are counted by module path, not by package, so an indexed example.org/sdk beside
	// example.org/sdk/v2 leaves a third repository's sdk/v2 calls unlinked; upgrade to the longest matching
	// module path if both module generations are indexed in practice
	return func(importPath string) *golang.PeerPackage {
		var owner *golang.View
		for _, v := range views {
			if importPath != v.ModulePath && !strings.HasPrefix(importPath, v.ModulePath+"/") {
				continue
			}
			if owner != nil {
				return nil // two claimants: no owner
			}
			owner = v
		}
		if owner == nil {
			return nil
		}
		return owner.Packages[importPath]
	}
}

// passPeers reads, once, what one pass (or one watch parse) of pw resolves
// with: the registry and the root go.mod's module path.
func (c *Component) passPeers(pw *pathWatcher) passPeers {
	if c.peers == nil {
		return passPeers{}
	}
	_, hasGo := pw.parsers["go"].(peerViewer)
	_, hasJava := pw.parsers["java"].(javaPeerViewer)
	if !hasGo && !hasJava {
		return passPeers{}
	}
	var out passPeers
	if hasGo {
		root, err := golang.ReadRootModule(pw.root)
		if err != nil {
			out.err = err
		}
		out.root = root
	}
	var reader *Component
	if c.frozen() {
		reader = c
	}
	lookup, javaLookup := c.peers.readBoth(c.authority, pw, reader, peerLangs{goLang: hasGo, java: hasJava})
	if hasGo && out.err == nil {
		out.lookup = lookup
	}
	if hasJava {
		out.java = javaLookup
	}
	return out
}

// installView publishes pw's view after a full pass. The candidate is built
// from the folded pass and installed only once the pass completed uncancelled
// and the publisher accepted every publication it required; otherwise the
// previous successful view stays, or the path stays unavailable before its
// first success (D2).
//
// shortcut: watch-only edits reach peers at the next sweep; upgrade if sweeps are disabled in practice
func (c *Component) installView(ctx context.Context, pw *pathWatcher, results []*semsourceast.ParseResult, accepted bool, peers passPeers) {
	if c.peers == nil || ctx.Err() != nil {
		return
	}
	c.installJavaView(pw, results, accepted)
	if _, ok := pw.parsers["go"].(peerViewer); !ok {
		return
	}
	if peers.err != nil {
		c.logger.Warn("Go declaration view not refreshed: the root go.mod could not be read; other repositories keep linking to the previous view",
			"path", pw.root, "error", peers.err)
		return
	}
	if !accepted {
		c.logger.Info("Go declaration view not refreshed: a publication of this pass was refused; other repositories keep linking to the previous view",
			"path", pw.root)
		return
	}
	parser, ok := pw.parsers["go"].(peerViewer)
	if !ok {
		return
	}
	pw.parseMu.Lock()
	view := parser.BuildView(results, peers.root)
	pw.parseMu.Unlock()
	if view == nil {
		c.peers.withdraw(c.authority, pw)
		return
	}
	c.peers.install(c.authority, c, pw, view)
}

// installJavaView publishes pw's Java view after a full pass, under
// installView's rule: only a pass whose publications were all accepted
// replaces the previous view (java-cross-repository-calls D2).
//
// shortcut: watch-only edits reach peers at the next sweep, as for Go; upgrade if sweeps are disabled in practice
func (c *Component) installJavaView(pw *pathWatcher, results []*semsourceast.ParseResult, accepted bool) {
	parser, ok := pw.parsers["java"].(javaPeerViewer)
	if !ok {
		return
	}
	if !accepted {
		c.logger.Info("Java type view not refreshed: a publication of this pass was refused; other repositories keep linking to the previous view",
			"path", pw.root)
		return
	}
	pw.parseMu.Lock()
	view := parser.BuildView(results)
	pw.parseMu.Unlock()
	if view == nil {
		c.peers.withdrawJava(c.authority, pw)
		return
	}
	c.peers.installJava(c.authority, c, pw, view)
}
