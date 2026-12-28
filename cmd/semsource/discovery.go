package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/sourcespawn"
	"github.com/c360studio/semsource/internal/subwatch"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
	"github.com/c360studio/semsource/workspace"
)

// discoveryOwner is one discovering parent source and the component names
// its discovery admits this boot. When its discovery failed or was partial (a
// listing error, a missing checkout, or a branch whose worktree could not be
// created), every name recorded for it at the previous boot is kept rather
// than deleted (source-discovery spec): a recorded name says nothing about
// which branch or worktree path produced it. keptPrior reports that such
// names were kept, so this boot's admitted set is not the parent's full one.
type discoveryOwner struct {
	parent, kind string
	failed       bool
	names        map[string]bool
	// built is the config this owner built for each of its names: another
	// owner can build the same name from other roots, and desired keeps
	// only the last one (design D4).
	built     map[string]types.ComponentConfig
	keptPrior bool
	// root and empty are set for a submodule parent whose inventory was
	// listed: its checkout and the absolute paths of its links whose
	// gitlink exists but whose tree is empty.
	root  string
	empty []string
	// legacy and links are for mapping a name built before #914, when the
	// parent slug was only legacy: the parent's slug then, and the paths of
	// its listed links (materialized or empty), slash-separated relative to
	// root (design D3).
	legacy string
	links  []string
	// held is the recorded disabled names kept because their link is at or
	// beneath an empty one; removed is the fully removed submodule paths,
	// relative to root (design D2, D3).
	held    map[string]bool
	removed map[string]bool
}

// discoveryPlan is what boot-time discovery found: the components it admits
// this boot, the entry each was built from, every discovering parent, and the
// per-parent states.
type discoveryPlan struct {
	desired semconfig.ComponentConfigs
	entries map[string]config.SourceEntry
	owners  []*discoveryOwner
	states  []config.DiscoveryState
	// watches is what the runtime check compares, one per state.
	watches []sourcemanifest.DiscoveryWatch
	// found is every component discovery built, in build order, before
	// desired keeps one per instance name: two parents can build one name
	// from different roots, and the collision check must see both (#349).
	found []sourcespawn.PlannedComponent
	// rehome is the disabled names put again, still disabled, with the
	// config of the parent that still builds them after another moved on.
	rehome map[string]bool
}

func (p *discoveryPlan) owner(parent, kind string, failed bool) *discoveryOwner {
	o := &discoveryOwner{parent: parent, kind: kind, failed: failed, names: map[string]bool{},
		built: map[string]types.ComponentConfig{}}
	p.owners = append(p.owners, o)
	return o
}

func (p *discoveryPlan) add(o *discoveryOwner, entry config.SourceEntry, opts sourcespawn.Options) error {
	built, err := sourcespawn.Build(entry, opts)
	if err != nil {
		return err
	}
	for name, cc := range built {
		p.found = append(p.found, sourcespawn.PlannedComponent{Instance: name, Config: cc})
		p.desired[name] = cc
		p.entries[name] = entry
		o.names[name] = true
		o.built[name] = cc
	}
	return nil
}

// admitDiscovered plans boot-time discovery, reports each discovering source's
// state, and reconciles the discovered components into the configuration in
// effect. It returns what the runtime check compares against this boot.
func admitDiscovered(ctx context.Context, cfg *config.Config, expand *config.ExpandResult, file semconfig.ComponentConfigs, store sourcespawn.ConfigStore, logger *slog.Logger) ([]sourcemanifest.DiscoveryWatch, error) {
	opts := sourcespawn.Options{
		Org:           cfg.Namespace,
		WorkspaceDir:  cfg.WorkspaceDir,
		MediaStoreDir: cfg.MediaStoreDir,
	}
	plan, err := planDiscovery(ctx, cfg, expand, opts)
	if err != nil {
		return nil, err
	}
	for _, st := range plan.states {
		logger.Info("source discovery", "source", st.Source, "kind", st.Kind, "state", st.State,
			"error", st.Error, "not_admitted", st.NotAdmitted)
	}
	if err := reconcileDiscovery(ctx, store, plan, file, opts, logger); err != nil {
		return nil, err
	}
	// Owners and watches are appended together, one each per parent.
	for i, o := range plan.owners {
		plan.watches[i].Partial = o.keptPrior
		plan.watches[i].Removed = o.removed
	}
	return plan.watches, nil
}

// uniqueParentSlug is a submodule parent's instance-name slug: the readable
// part (its project or checkout folder slug) and 8 hex of the SHA-256 of its
// declared source key (url + path), which discovery owns parents by, so no
// two declared parents build one submodule instance name (#914, design D1).
func uniqueParentSlug(readable, sourceKey string) string {
	sum := sha256.Sum256([]byte(sourceKey))
	return readable + "-" + hex.EncodeToString(sum[:])[:8]
}

// planDiscovery collects the branch components expansion found, the clone
// component of every remote multi-branch source, and the materialized
// submodules of every single-branch repo or git source. It fails only when a
// found source cannot be built; a discovery failure is a state, never an
// error.
func planDiscovery(ctx context.Context, cfg *config.Config, expand *config.ExpandResult, opts sourcespawn.Options) (*discoveryPlan, error) {
	plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}, states: expand.Discovery}
	for i, ref := range expand.Watchers {
		if i >= len(expand.Discovery) {
			break
		}
		state := expand.Discovery[i]
		failed := state.State == config.DiscoveryListingFailed || state.State == config.DiscoveryAwaitingCheckout ||
			len(state.Skipped) > 0
		o := plan.owner(ref.Source.URL+ref.Source.Path, "branch", failed)
		entries := ref.Entries
		if ref.Source.URL != "" {
			// The clone keeps the checkout current and ingests the default
			// branch (owner ruling 2026-11-18); the remote's other branches
			// were listed and fetched by expansion (#303).
			entries = append([]config.SourceEntry{config.ParentCloneEntry(ref.Source)}, entries...)
		}
		for _, entry := range entries {
			if err := plan.add(o, entry, opts); err != nil {
				return nil, fmt.Errorf("discovered branch source %s: %w", entry.URL+entry.Path, err)
			}
		}
		interval, _ := time.ParseDuration(ref.BranchPollInterval) // invalid or unset: the default
		plan.watches = append(plan.watches, sourcemanifest.DiscoveryWatch{
			DiscoveryState: state, RepoPath: ref.RepoPath, Patterns: ref.Patterns, MaxBranches: ref.MaxBranches,
			Interval: interval, URL: ref.Source.URL,
		})
	}

	// The declared sources, not the expanded ones: expansion drops a repo's
	// languages and project from its git child.
	for _, src := range expand.Declared {
		if (src.Type != "repo" && src.Type != "git") || src.BranchSlug != "" || len(src.Branches) > 0 {
			continue // per-branch submodule expansion is a non-goal
		}
		if src.Submodules != nil && !*src.Submodules {
			continue
		}
		repoPath := src.Path
		if repoPath == "" && src.URL != "" {
			repoPath = filepath.Join(cfg.WorkspaceDir, workspace.URLToSlug(src.URL))
		}
		if repoPath == "" {
			continue
		}
		legacySlug := entityid.SystemSlug(repoPath)
		if src.Project != "" {
			legacySlug = entityid.SystemSlug(src.Project)
		}
		parentSlug := uniqueParentSlug(legacySlug, src.URL+src.Path)
		state := config.DiscoveryState{Source: src.URL + src.Path, Kind: "submodule", State: config.DiscoveryOK}
		var entries []config.SourceEntry
		var empty, links []string
		listed := false
		if _, err := os.Stat(repoPath); errors.Is(err, fs.ErrNotExist) {
			state.State = config.DiscoveryAwaitingCheckout
		} else if expanded, pins, unpopulated, err := subwatch.Expand(ctx, subwatch.Config{
			RepoPath: repoPath, ParentSlug: parentSlug, Languages: src.EffectiveLanguages(), Watch: src.Watch,
		}); err != nil {
			state.State, state.Error = config.DiscoveryListingFailed, err.Error()
			if errors.Is(err, workspace.ErrNotRepoRoot) {
				state.State = config.DiscoveryRefused
			}
		} else {
			state.Admitted, entries, listed = pins, expanded, true
			links = append(slices.Sorted(maps.Keys(pins)), unpopulated...)
			for _, rel := range unpopulated {
				empty = append(empty, filepath.Join(filepath.Clean(repoPath), filepath.FromSlash(rel)))
			}
		}
		// A refused parent keeps nothing it recorded: its children retire.
		o := plan.owner(state.Source, "submodule",
			state.State == config.DiscoveryListingFailed || state.State == config.DiscoveryAwaitingCheckout)
		if listed {
			o.root, o.empty, o.legacy, o.links = filepath.Clean(repoPath), empty, legacySlug, links
		}
		for _, entry := range entries {
			if err := plan.add(o, entry, opts); err != nil {
				return nil, fmt.Errorf("submodule source %s: %w", entry.Path, err)
			}
		}
		plan.states = append(plan.states, state)
		plan.watches = append(plan.watches, sourcemanifest.DiscoveryWatch{DiscoveryState: state, RepoPath: repoPath})
	}
	return plan, nil
}

// record is the ownership record this boot writes, and the names discovery
// owns and must keep, given the previous boot's record: every recorded name
// is owned; a failed parent keeps its recorded names and records them again.
func (p *discoveryPlan) record(prev []sourcemanifest.DiscoveredRecord) (next []sourcemanifest.DiscoveredRecord, owned, protected map[string]bool) {
	owned, protected = map[string]bool{}, map[string]bool{}
	prevBy := map[string][]string{}
	for _, r := range prev {
		prevBy[r.Kind+" "+r.Parent] = append(prevBy[r.Kind+" "+r.Parent], r.Components...)
		for _, name := range r.Components {
			owned[name] = true
		}
	}
	for _, o := range p.owners {
		names := maps.Clone(o.names)
		for name := range o.held {
			names[name] = true
		}
		if o.failed {
			for _, name := range prevBy[o.kind+" "+o.parent] {
				// A recorded name this boot admits anyway (the clone) is
				// known membership; only the others make the set partial.
				if !o.names[name] {
					o.keptPrior = true
				}
				names[name], protected[name] = true, true
			}
		}
		if len(names) > 0 {
			next = append(next, sourcemanifest.DiscoveredRecord{Parent: o.parent, Kind: o.kind, Components: slices.Sorted(maps.Keys(names))})
		}
	}
	slices.SortFunc(next, func(a, b sourcemanifest.DiscoveredRecord) int {
		return strings.Compare(a.Kind+" "+a.Parent, b.Kind+" "+b.Parent)
	})
	return next, owned, protected
}

// pendingRecord is prev with next's names added: the record to hold while
// this boot's puts and deletes are in flight.
func pendingRecord(prev, next []sourcemanifest.DiscoveredRecord) []sourcemanifest.DiscoveredRecord {
	by := map[string]map[string]bool{}
	keyed := map[string]sourcemanifest.DiscoveredRecord{}
	for _, r := range append(slices.Clone(prev), next...) {
		k := r.Kind + " " + r.Parent
		if by[k] == nil {
			by[k], keyed[k] = map[string]bool{}, r
		}
		for _, name := range r.Components {
			by[k][name] = true
		}
	}
	var out []sourcemanifest.DiscoveredRecord
	for _, k := range slices.Sorted(maps.Keys(by)) {
		r := keyed[k]
		out = append(out, sourcemanifest.DiscoveredRecord{Parent: r.Parent, Kind: r.Kind, Components: slices.Sorted(maps.Keys(by[k]))})
	}
	return out
}

// previousRecord reads the ownership record the previous boot wrote into the
// next-boot manifest; none before the first discovering boot.
func previousRecord(effective semconfig.ComponentConfigs) ([]sourcemanifest.DiscoveredRecord, error) {
	envelope, ok := effective["source-manifest"]
	if !ok {
		return nil, nil
	}
	var m sourcemanifest.Config
	if err := json.Unmarshal(envelope.Config, &m); err != nil {
		return nil, fmt.Errorf("decode next-boot source-manifest: %w", err)
	}
	return m.Discovered, nil
}

// reconcileDiscovery makes the configuration in effect hold exactly the
// discovered components, before the service manager snapshots it. It puts a
// discovered component that is missing or differs, unless a runtime removal
// disabled it (owner ruling Q1). It deletes an enabled component the previous
// boot's record names that nothing discovered or the file generates, unless
// its parent's discovery failed. It then rewrites the next-boot manifest so
// its sources, expected count and record match. It touches no other name.
func reconcileDiscovery(ctx context.Context, store sourcespawn.ConfigStore, plan *discoveryPlan, file semconfig.ComponentConfigs, opts sourcespawn.Options, logger *slog.Logger) error {
	effective := store.GetConfig().Get().Components
	prev, err := previousRecord(effective)
	if err != nil {
		return err
	}
	carried := plan.followRemovals(effective, prev, logger)
	next, owned, protected := plan.record(prev)
	carried = plan.keepNeeded(effective, carried, next, file)
	// Refused before any write, over the retained and discovered sets apart:
	// a put would replace a retained component of the same name (#349).
	if err := checkDiscoveryCollisions(ctx, effective, plan, file, owned, protected); err != nil {
		return err
	}
	// Record what this boot is about to put before putting it, so a boot that
	// fails partway leaves no component that no record names.
	if pending := pendingRecord(prev, next); !reflect.DeepEqual(pending, prev) {
		if err := sourcemanifest.RewriteDesiredManifest(ctx, store, opts, nil, nil, &pending); err != nil {
			return err
		}
	}
	admitted := 0
	for name, want := range plan.desired {
		have, exists := effective[name]
		if exists && ((!have.Enabled && !plan.rehome[name]) || reflect.DeepEqual(have, want)) {
			continue
		}
		if err := store.PutComponentToKV(ctx, name, want); err != nil {
			return fmt.Errorf("admit discovered component %s: %w", name, err)
		}
		admitted++
	}
	var removed []string
	// After the puts: a stop between them leaves the removal held by the
	// carried name, and the next boot finds the old one still recorded.
	for _, name := range carried {
		if err := store.DeleteComponentFromKV(ctx, name); err != nil {
			return fmt.Errorf("delete superseded submodule removal %s: %w", name, err)
		}
		removed = append(removed, name)
	}
	for name, have := range effective {
		if !plan.retires(name, have, file, owned, protected) {
			continue
		}
		if err := store.DeleteComponentFromKV(ctx, name); err != nil {
			return fmt.Errorf("retire discovered component %s: %w", name, err)
		}
		removed = append(removed, name)
	}
	if admitted > 0 || len(removed) > 0 {
		logger.Info("discovery reconciled", "admitted", admitted, "retired", removed)
	}
	now := store.GetConfig().Get().Components
	plan.markRemoved(now)
	sources, gone := manifestDelta(now, plan, owned)
	added := make([]sourcemanifest.ManifestSource, 0, len(sources))
	for _, src := range sources {
		added = append(added, sourcemanifest.ManifestSourceFromEntry(src))
	}
	return sourcemanifest.RewriteDesiredManifest(ctx, store, opts, added, gone, &next)
}

// submoduleKinds are the factories one submodule pin builds (subwatch's
// ast, docs and config entries): a link is fully removed when each is off.
var submoduleKinds = []string{"ast-source", "doc-source", "cfgfile-source"}

// followRemovals makes a runtime removal of a submodule component follow its
// link and kind (design D2). For each name a listed submodule parent recorded
// that this boot does not build and that a runtime removal disabled: when
// this boot builds the same factory over the same roots (a moved pin), that
// component is planned disabled and the old name is returned for deletion
// after the puts; otherwise, when its roots are at or beneath a link whose
// gitlink exists but whose tree is empty (a plain clone before init, nested
// links included), the name is held: recorded again and left in place.
//
// A name several owners build is planned disabled only when every one of
// them carries a removal to it, or it is disabled in effect already;
// otherwise it stays enabled, the old names are left, and a warning names
// the parents (design D4, owner answer A). keepNeeded then spares any old
// name another parent still needs.
func (p *discoveryPlan) followRemovals(effective semconfig.ComponentConfigs, prev []sourcemanifest.DiscoveredRecord, logger *slog.Logger) (carried []string) {
	carries := map[string]map[*discoveryOwner][]string{} // new name -> carrying owner -> old names
	for _, o := range p.owners {
		if o.kind != "submodule" || o.failed || o.root == "" {
			continue
		}
		for _, r := range prev {
			if r.Kind != o.kind || r.Parent != o.parent {
				continue
			}
			for _, old := range r.Components {
				have, ok := effective[old]
				if !ok || have.Enabled || o.names[old] {
					continue
				}
				roots, err := sourcespawn.ComponentRoots(old, have)
				if err != nil || len(roots) == 0 {
					continue // not a source envelope: nothing to follow
				}
				roots = p.localRoots(o, old, roots)
				if name := o.match(have.Name, roots); name != "" {
					if carries[name] == nil {
						carries[name] = map[*discoveryOwner][]string{}
					}
					carries[name][o] = append(carries[name][o], old)
				} else if beneathAny(roots, o.empty) {
					if o.held == nil {
						o.held = map[string]bool{}
					}
					o.held[old] = true
				}
			}
		}
	}
	shared := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(carries)) {
		by := carries[name]
		// Disabled in effect already: carrying turns no parent off.
		if have, ok := effective[name]; (!ok || have.Enabled) && len(by) < len(p.builders(name)) {
			shared[name] = true // enabled wins: nothing is carried to it
			continue
		}
		want := p.desired[name]
		want.Enabled = false
		p.desired[name] = want
		for _, olds := range by {
			carried = append(carried, olds...)
		}
	}
	for name := range p.desired {
		if have, ok := effective[name]; ok && !have.Enabled && len(p.builders(name)) > 1 {
			shared[name] = true // Q1 keeps it off for every builder
		}
	}
	for _, name := range slices.Sorted(maps.Keys(shared)) {
		have, exists := effective[name]
		// A guard: each declared parent builds its own names (#914, design
		// D4), so only two parents of one source key reach here.
		logger.Warn("submodule component is shared by several parent sources: a runtime removal is kept "+
			"only when every one of them removed it, and a removal of the shared name stops all of them",
			"component", name, "parents", p.builders(name),
			"enabled", p.desired[name].Enabled && (!exists || have.Enabled))
	}
	slices.Sort(carried)
	return slices.Compact(carried)
}

// localRoots maps roots that another parent's build of a shared name left
// in the stored config of name onto o's checkout, so each parent matches its
// own link. A root that is not a link o builds or holds and lies beneath
// another listed parent's checkout maps by its path beneath that checkout
// (the deepest one holding it; design D4 of #913).
// Otherwise, as a name built before #914 can hold a root of a parent that is
// absent now (design D3): by the folder name the two checkouts share, then by
// the one link whose pre-#914 suffix name carries.
func (p *discoveryPlan) localRoots(o *discoveryOwner, name string, roots []string) []string {
	out := slices.Clone(roots)
	for i, r := range roots {
		// Own only when it is a link o builds or holds: a checkout nested in
		// o's (a linked worktree declared as another source) stores roots
		// inside o.root that are not o's links (review round 2).
		if within(r, o.root) && (o.buildsRoot(r) || beneathAny([]string{r}, o.empty)) {
			continue
		}
		var from string
		for _, q := range p.owners {
			if q != o && q.kind == "submodule" && q.root != "" && len(q.root) > len(from) && within(r, q.root) {
				from = q.root
			}
		}
		if rel, err := filepath.Rel(from, r); from != "" && err == nil {
			out[i] = filepath.Join(o.root, rel)
		} else if local := o.byFolderName(r); local != "" {
			out[i] = local
		} else if local := o.byLegacySuffix(name, r); local != "" {
			out[i] = local
		}
	}
	return out
}

// byFolderName reads r as a root beneath a checkout of o's folder name: for
// each occurrence of that name as a whole segment of r, outermost first, the
// rest of r beneath o.root; the first that is a root o builds this boot or
// lies at or beneath an empty link (design D3 step 1). "" when none is.
func (o *discoveryOwner) byFolderName(r string) string {
	sep := string(filepath.Separator)
	marker := sep + filepath.Base(o.root) + sep
	for at := 0; ; {
		i := strings.Index(r[at:], marker)
		if i < 0 {
			return ""
		}
		at += i + len(marker) - 1 // keep the separator before the rest
		local := filepath.Join(o.root, r[at:])
		if o.buildsRoot(local) || beneathAny([]string{local}, o.empty) {
			return local
		}
	}
}

// buildsRoot reports whether some component o builds this boot is rooted at
// root.
func (o *discoveryOwner) buildsRoot(root string) bool {
	for n, cc := range o.built {
		if roots, err := sourcespawn.ComponentRoots(n, cc); err == nil && slices.Contains(roots, root) {
			return true
		}
	}
	return false
}

// byLegacySuffix maps r through name's pre-#914 suffix (design D3 step 2):
// the whole-segment tails of r that are a link o lists or lie beneath one of
// its empty links (a descendant the inventory cannot list) are candidates,
// and the one whose full legacy suffix ends name maps to that tail beneath
// o.root. "" when none or several do.
func (o *discoveryOwner) byLegacySuffix(name, r string) string {
	if o.legacy == "" {
		return ""
	}
	segs := strings.Split(filepath.ToSlash(r), "/")
	first := 1 // an absolute root's first segment is empty
	if !filepath.IsAbs(r) {
		first = 0 // a root of a parent declared as "." is the link path itself (review round 1)
	}
	var found string
	for i := first; i < len(segs); i++ {
		tail := strings.Join(segs[i:], "/")
		local := filepath.Join(o.root, filepath.FromSlash(tail))
		if !slices.Contains(o.links, tail) && !beneathAny([]string{local}, o.empty) {
			continue
		}
		if !strings.HasSuffix(name, "-"+entityid.SystemSlug(subwatch.Suffix(o.legacy, tail))) {
			continue
		}
		if found != "" && found != local {
			return "" // ambiguous
		}
		found = local
	}
	return found
}

// keepNeeded drops from carried the old names another parent still builds,
// holds or keeps (the next record) or the file generates: a carry deletes
// only what no one needs. A kept name another parent builds is put disabled
// with that parent's config, so its own later move matches it (design D4).
func (p *discoveryPlan) keepNeeded(effective semconfig.ComponentConfigs, carried []string, next []sourcemanifest.DiscoveredRecord, file semconfig.ComponentConfigs) []string {
	needed := map[string]bool{}
	for _, r := range next {
		for _, name := range r.Components {
			needed[name] = true
		}
	}
	return slices.DeleteFunc(carried, func(name string) bool {
		_, generated := file[name]
		if !needed[name] && !generated {
			return false
		}
		if want, ok := p.desired[name]; ok {
			want.Enabled = false
			p.desired[name] = want
			if !reflect.DeepEqual(effective[name], want) {
				if p.rehome == nil {
					p.rehome = map[string]bool{}
				}
				p.rehome[name] = true
			}
		}
		return true
	})
}

// builders is the parents whose discovery builds or holds name this boot.
func (p *discoveryPlan) builders(name string) []string {
	var parents []string
	for _, o := range p.owners {
		if o.names[name] || o.held[name] {
			parents = append(parents, o.parent)
		}
	}
	return parents
}

// match is the name o builds this boot from factory over roots, judged by
// o's own config, or "" when it builds none.
func (o *discoveryOwner) match(factory string, roots []string) string {
	for _, name := range slices.Sorted(maps.Keys(o.names)) {
		cc := o.built[name]
		if cc.Name != factory {
			continue
		}
		if r, err := sourcespawn.ComponentRoots(name, cc); err == nil && slices.Equal(r, roots) {
			return name
		}
	}
	return ""
}

// within reports whether path is dir or inside it, by whole segments. Paths
// are cleaned, so beneath "." (a parent declared as the working directory)
// is every relative path that does not climb out of it.
func within(path, dir string) bool {
	if dir == "." {
		return !filepath.IsAbs(path) && path != ".." && !strings.HasPrefix(path, ".."+string(filepath.Separator))
	}
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// beneathAny reports whether every root is one of dirs or inside one,
// comparing whole path segments.
func beneathAny(roots, dirs []string) bool {
	for _, root := range roots {
		if !slices.ContainsFunc(dirs, func(dir string) bool { return within(root, dir) }) {
			return false
		}
	}
	return len(roots) > 0
}

// markRemoved records, per listed submodule parent, the submodule paths
// whose every kind is disabled in now, counting the components built this
// boot and the held names each at its own path (design D3): the runtime
// check reports nothing pending for them.
func (p *discoveryPlan) markRemoved(now semconfig.ComponentConfigs) {
	for _, o := range p.owners {
		if o.kind != "submodule" || o.root == "" {
			continue
		}
		off, on := map[string]map[string]bool{}, map[string]bool{}
		for name := range o.names {
			// This owner's roots, the enabled flag in effect.
			cc := o.built[name]
			roots, err := sourcespawn.ComponentRoots(name, cc)
			if err == nil {
				o.notePath(roots, cc.Name, now[name].Enabled, off, on)
			}
		}
		for name := range o.held {
			// The stored roots, read as this owner's own path (design D3).
			cc := now[name]
			roots, err := sourcespawn.ComponentRoots(name, cc)
			if err == nil {
				o.notePath(p.localRoots(o, name, roots), cc.Name, cc.Enabled, off, on)
			}
		}
		for rel, kinds := range off {
			if on[rel] || slices.ContainsFunc(submoduleKinds, func(k string) bool { return !kinds[k] }) {
				continue
			}
			if o.removed == nil {
				o.removed = map[string]bool{}
			}
			o.removed[rel] = true
		}
	}
}

// notePath files one component of factory over roots under its submodule
// path relative to o.root: as an enabled path, or as a disabled kind of it.
func (o *discoveryOwner) notePath(roots []string, factory string, enabled bool, off map[string]map[string]bool, on map[string]bool) {
	if len(roots) == 0 {
		return
	}
	rel, err := filepath.Rel(o.root, roots[0])
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return // not beneath this parent's checkout
	}
	rel = filepath.ToSlash(rel)
	if enabled {
		on[rel] = true
		return
	}
	if off[rel] == nil {
		off[rel] = map[string]bool{}
	}
	off[rel][factory] = true
}

// retires reports whether reconcile deletes the component in effect under
// name: an enabled component the previous record owns that nothing discovered
// or the file generates, unless its parent's discovery failed.
func (p *discoveryPlan) retires(name string, have types.ComponentConfig, file semconfig.ComponentConfigs, owned, protected map[string]bool) bool {
	if !have.Enabled || !owned[name] || protected[name] {
		return false
	}
	_, desired := p.desired[name]
	_, generated := file[name]
	return !desired && !generated
}

// manifestDelta is what the next-boot manifest must hold after reconcile,
// read from the configuration now in effect rather than from this attempt's
// writes: an earlier boot may have committed its puts or deletes and failed
// its manifest write. sources are the entries of the enabled discovered
// components, in a stable order so an unchanged manifest stays byte-equal;
// gone are the recorded names that nothing discovers and the configuration
// no longer holds.
func manifestDelta(now semconfig.ComponentConfigs, plan *discoveryPlan, owned map[string]bool) (sources []config.SourceEntry, gone []string) {
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(plan.desired)) {
		if !now[name].Enabled {
			continue
		}
		entry := plan.entries[name]
		if key := fmt.Sprintf("%+v", entry); !seen[key] {
			seen[key] = true
			sources = append(sources, entry)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(owned)) {
		_, desired := plan.desired[name]
		_, present := now[name]
		if !desired && !present {
			gone = append(gone, name)
		}
	}
	return sources, gone
}

// instanceNames is the set of component names the entries build.
func instanceNames(entries []config.SourceEntry, opts sourcespawn.Options) map[string]struct{} {
	out := map[string]struct{}{}
	for _, entry := range entries {
		built, err := sourcespawn.InstanceNames(entry, opts)
		if err != nil {
			continue
		}
		for name := range built {
			out[name] = struct{}{}
		}
	}
	return out
}
