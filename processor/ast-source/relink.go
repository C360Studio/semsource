package astsource

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	semsourceast "github.com/c360studio/semsource/source/ast"
)

// This file is the frozen re-link (one-shot-relationship-links D1, D2). A walk
// reads the other paths' Go declaration views once, when it starts, so a path
// indexed once whose walk began before another path's first view installed
// keeps that path's calls unlinked: no sweep or watch parse comes. The peer
// registry marks such a path; once its seed is over, one coalesced worker
// walks it again and republishes, reconciled, the files whose resolved calls
// changed, but only when the walk resolved against what the seed did.

// errRelinkRefused is a re-link whose walk did not resolve against its seed's
// inputs: nothing is published and the view stays.
var errRelinkRefused = errors.New("checkout differs from its seed")

// relinkMissedPeers starts the re-link worker for a frozen source whose seed
// is over, unless one is running or the source has stopped.
func (c *Component) relinkMissedPeers() {
	if c.peers != nil {
		c.peers.admit(c, c.startRelink)
	}
}

// startRelink is relinkMissedPeers for a caller holding the registry lock,
// which has checked the source has not stopped. A running worker picks up the
// new marks. A watched or swept source ignores it: its next sweep walks again.
func (c *Component) startRelink() {
	if !c.frozen() || !c.seedDone.Load() {
		return
	}
	if !c.relinkRunning.CompareAndSwap(false, true) {
		return
	}
	ctx := c.relinkCtx
	c.workers.Go(func() {
		if c.relinkIdle != nil {
			defer c.relinkIdle()
		}
		for {
			for _, pw := range c.watchers {
				if ctx.Err() != nil {
					c.relinkRunning.Store(false)
					return
				}
				if pw.relinkOwed.Swap(false) {
					c.relinkPath(ctx, pw)
				}
			}
			c.relinkRunning.Store(false)
			// A mark set after its path was visited above, and before the
			// flag cleared, found the worker still running: take it back.
			if !c.anyRelinkOwed() || !c.relinkRunning.CompareAndSwap(false, true) {
				return
			}
		}
	})
}

func (c *Component) anyRelinkOwed() bool {
	for _, pw := range c.watchers {
		if pw.relinkOwed.Load() {
			return true
		}
	}
	return false
}

// relinkPath walks a frozen path again behind relinkGuard and reports what it
// did.
func (c *Component) relinkPath(ctx context.Context, pw *pathWatcher) {
	_, published, err := c.reindexPathGuarded(ctx, pw, c.relinkGuard(pw))
	switch {
	case ctx.Err() != nil:
		c.logger.Info("re-link of a frozen path stopped", "path", pw.root)
	case errors.Is(err, errRelinkRefused):
		c.logger.Warn("frozen checkout no longer matches its seed; its calls into another repository are not re-linked",
			"path", pw.root, "reason", err)
	case err != nil:
		c.logger.Warn("re-link of a frozen path failed", "path", pw.root, "error", err)
	default:
		c.logger.Info("frozen path re-linked after another repository's first index",
			"path", pw.root, "files_republished", published)
	}
}

// relinkGuard accepts a re-link walk only when it resolved against its
// seed's inputs: the same parsed files with the same content, the same files
// failing to parse, a readable root go.mod, every module, workspace and
// package input its parses read also read by the seed's with the same value,
// the same type-check module files, and every file type-checked or not as
// the seed's was (an input only the go command reads, such as an embedded
// file, changes that). Anything else, a key the seed never read included,
// refuses. It runs after the pass's type check.
func (c *Component) relinkGuard(pw *pathWatcher) func([]*semsourceast.ParseResult, passPeers) error {
	return func(results []*semsourceast.ParseResult, peers passPeers) error {
		if peers.err != nil {
			return fmt.Errorf("%w: the root go.mod could not be read: %v", errRelinkRefused, peers.err)
		}
		if !maps.Equal(pw.parseFailed, pw.seedFailed) {
			return fmt.Errorf("%w: the files that fail to parse changed", errRelinkRefused)
		}
		if len(results) != len(pw.seedHashes) {
			return fmt.Errorf("%w: %d files parsed, the seed parsed %d", errRelinkRefused, len(results), len(pw.seedHashes))
		}
		for _, r := range results {
			if h, ok := pw.seedHashes[r.Path]; !ok || h != r.Hash {
				return fmt.Errorf("%w: %s changed", errRelinkRefused, r.Path)
			}
		}
		if ok, key := peers.inputs.CoveredBy(pw.seedInputs); !ok {
			return fmt.Errorf("%w: resolution input %q", errRelinkRefused, key)
		}
		if pw.routes[".go"] == "go" {
			now := checkInputs(pw.root, results)
			for _, k := range slices.Sorted(maps.Keys(now)) {
				if was, ok := pw.seedCheckInputs[k]; !ok || was != now[k] {
					return fmt.Errorf("%w: type-check input %q", errRelinkRefused, k)
				}
			}
			if len(now) != len(pw.seedCheckInputs) {
				return fmt.Errorf("%w: the type-check inputs changed", errRelinkRefused)
			}
			if !maps.Equal(providers(results), pw.seedProviders) {
				return fmt.Errorf("%w: a file's type-check outcome changed", errRelinkRefused)
			}
		}
		return nil
	}
}

// providers is each result's file provider (checked or hand; "" for a file
// the type checker does not cover).
func providers(results []*semsourceast.ParseResult) map[string]string {
	out := make(map[string]string, len(results))
	for _, r := range results {
		if r.FileEntity != nil {
			out[r.Path] = r.FileEntity.Provider
		}
	}
	return out
}
