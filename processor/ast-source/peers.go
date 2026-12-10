package astsource

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// peerViewer is implemented by parsers that publish a view of the declarations
// a pass admitted and resolve calls against other paths' views (Go;
// go-cross-repository-call-edges D1, D2).
type peerViewer interface {
	SetPeers(lookup golang.PeerLookup, rootModule string)
	BuildView(results []*semsourceast.ParseResult, rootModule string) *golang.View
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

// peerRead is one path's last registry read.
type peerRead struct {
	authority entityid.Authority
	owner     *Component
	saw       map[*pathWatcher]bool
}

type peerRegistration struct {
	owner *Component
	view  *golang.View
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
	_, known := regs[pw]
	regs[pw] = peerRegistration{owner: owner, view: view}
	if !known {
		var owed []*Component
		for reader, read := range r.reads {
			if reader != pw && read.authority == authority && !read.saw[pw] {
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

// withdraw removes pw's registration: its root no longer declares a module.
func (r *peerRegistry) withdraw(authority entityid.Authority, pw *pathWatcher) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.paths[authority], pw)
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
	var views []*golang.View
	if owner == nil {
		r.mu.RLock()
		for pw, reg := range r.paths[authority] {
			if pw != self {
				views = append(views, reg.view)
			}
		}
		r.mu.RUnlock()
	} else {
		r.mu.Lock()
		saw := make(map[*pathWatcher]bool)
		for pw, reg := range r.paths[authority] {
			if pw != self {
				views = append(views, reg.view)
				saw[pw] = true
			}
		}
		if !owner.peersClosed { // a walk still reading at Stop registers nothing
			r.reads[self] = peerRead{authority: authority, owner: owner, saw: saw}
		}
		r.mu.Unlock()
	}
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
	if _, ok := pw.parsers["go"].(peerViewer); !ok {
		return passPeers{}
	}
	root, err := golang.ReadRootModule(pw.root)
	if err != nil {
		return passPeers{err: err}
	}
	if c.frozen() {
		return passPeers{lookup: c.peers.read(c.authority, pw, c), root: root}
	}
	return passPeers{lookup: c.peers.lookup(c.authority, pw), root: root}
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
