package codecontext

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
)

// Dependents page bounds (mcp-read-tool-contract D3).
const (
	defaultDependentsLimit = 25
	maxDependentsLimit     = 100
	// hydrateBatchSize bounds one batch hydration. A batch reply carries whole
	// entity states, measured at ~9.8 KB each on a Go corpus (PR #552), so one
	// batch passes NATS's default 1 MB max_payload at about 107 entities; 50
	// keeps a reply near half the limit.
	hydrateBatchSize = 50
)

// errDependentsPage is a dependents page outside its bounds, or one sent with a
// verb other than impact: a caller error, refused before any graph read.
var errDependentsPage = errors.New("dependents page: offset must be >= 0, limit 1-100, and only on impact")

// request is a fusion.Request plus the SemSource-owned fields the gateway reads
// before the engine sees it. The engine receives only the embedded Request.
type request struct {
	fusion.Request
	// Dependents asks an impact request to page each returned seed's direct
	// dependents (D3). Nil keeps the reply byte-identical to the engine's.
	Dependents *dependentsPage `json:"dependents,omitempty"`
}

// dependentsPage is the page an impact request may carry. A zero Limit is the
// default.
type dependentsPage struct {
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`
}

// validate applies the default limit and refuses a page outside its bounds or on
// a verb other than impact.
func (p *dependentsPage) validate(verb string) error {
	if p == nil {
		return nil
	}
	if p.Limit == 0 {
		p.Limit = defaultDependentsLimit
	}
	if verb != "impact" || p.Offset < 0 || p.Limit < 1 || p.Limit > maxDependentsLimit {
		return errDependentsPage
	}
	return nil
}

// reply is the engine's response plus, on a paged impact request, the dependents
// keyed by seed handle. Dependents is omitted when nil, so a reply without a page
// marshals byte-identically to the fusion.Response it embeds.
type reply struct {
	fusion.Response
	Dependents map[string]*dependents `json:"dependents,omitempty"`
}

// dependents is one seed's page of direct dependents. Complete is false when the
// read may have left a dependent out: the neighbors read failed or reported
// damaged entities, or a dependent did not hydrate.
type dependents struct {
	Entries    []dependent `json:"entries"`
	Total      int         `json:"total"`
	Offset     int         `json:"offset"`
	NextOffset *int        `json:"next_offset,omitempty"`
	Complete   bool        `json:"complete"`
}

// dependent is one entity with an incoming impact edge to the seed.
type dependent struct {
	Role       string `json:"role"`
	Name       string `json:"name"`
	Kind       string `json:"kind,omitempty"`
	Path       string `json:"path,omitempty"`
	Line       int    `json:"line,omitempty"`
	Handle     string `json:"handle"`
	Repository string `json:"repository"`
	Test       bool   `json:"test"`
}

// impactRoles maps each predicate the lens's impact facet walks to its incoming
// role, the same edge specs the engine's impact closure walks.
func impactRoles(lens fusion.Lens) (preds []string, roles map[string]string) {
	roles = make(map[string]string)
	for _, s := range lens.Edges() {
		if len(s.Facets) > 0 && !slices.Contains(s.Facets, fusion.FacetImpact) {
			continue
		}
		preds = append(preds, s.Predicate)
		roles[s.Predicate] = s.IncomingRole
	}
	return preds, roles
}

// listDependents reads every direct dependent of each seed node in resp: one
// incoming neighbors read per seed over the impact predicates, then the distinct
// sources hydrated in batches of at most hydrateBatchSize, continuing past a
// failed batch. It sorts each seed's dependents production first and returns the
// requested page. Read failures are reported per seed
// through Complete, never as an error: the impact answer itself stands.
func listDependents(ctx context.Context, g fusion.RetrievalClient, lens fusion.Lens, resp fusion.Response, page dependentsPage) map[string]*dependents {
	preds, roles := impactRoles(lens)
	out := make(map[string]*dependents)
	edges := make(map[string][]dependentEdge)
	var sources []string
	seen := make(map[string]bool)
	for _, n := range resp.Nodes {
		if n.Handle == "" || out[n.Handle] != nil {
			continue
		}
		d := &dependents{Entries: []dependent{}, Offset: page.Offset, Complete: true}
		out[n.Handle] = d
		nb, err := g.Neighbors(ctx, n.Handle, preds, fusion.Incoming)
		if err != nil {
			d.Complete = false
			continue
		}
		if nb.DamagedEntities > 0 {
			d.Complete = false
		}
		dedup := make(map[dependentEdge]bool, len(nb.Edges))
		for _, e := range nb.Edges {
			k := dependentEdge{role: roles[e.Predicate], source: e.Target}
			if dedup[k] {
				continue
			}
			dedup[k] = true
			edges[n.Handle] = append(edges[n.Handle], k)
			if !seen[e.Target] {
				seen[e.Target] = true
				sources = append(sources, e.Target)
			}
		}
	}

	hydrated := make(map[string]*fusion.Entity, len(sources))
	for chunk := range slices.Chunk(sources, hydrateBatchSize) {
		h, err := g.Entities(ctx, chunk)
		if err == nil {
			for _, e := range h.Entities {
				hydrated[e.ID] = e
			}
		}
	}
	for handle, d := range out {
		d.page(lens, edges[handle], hydrated, page)
	}
	return out
}

// dependentEdge is one distinct (role, source) incoming edge of a seed.
type dependentEdge struct{ role, source string }

// page builds d's entries from the seed's edges whose source hydrated, sorts
// them, and keeps the requested page. A source that did not hydrate makes d
// incomplete.
func (d *dependents) page(lens fusion.Lens, edges []dependentEdge, hydrated map[string]*fusion.Entity, page dependentsPage) {
	var all []dependent
	for _, e := range edges {
		ent := hydrated[e.source]
		if ent == nil {
			d.Complete = false
			continue
		}
		loc := lens.Location(ent)
		all = append(all, dependent{
			Role:       e.role,
			Name:       lens.Label(ent),
			Kind:       lens.Kind(ent),
			Path:       loc.Path,
			Line:       loc.Lines[0],
			Handle:     ent.ID,
			Repository: repositoryOf(ent.ID),
			Test:       ent.First(ast.CodeTest) != "",
		})
	}
	slices.SortFunc(all, compareDependents)
	d.Total = len(all)
	if page.Offset >= len(all) {
		return
	}
	end := min(page.Offset+page.Limit, len(all))
	d.Entries = all[page.Offset:end]
	if end < len(all) {
		next := end
		d.NextOffset = &next
	}
}

// compareDependents orders production before tests, then repository, path,
// line, role and handle, so pages are stable across reads.
func compareDependents(a, b dependent) int {
	if a.Test != b.Test {
		if !a.Test {
			return -1
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(a.Repository, b.Repository),
		cmp.Compare(a.Path, b.Path),
		cmp.Compare(a.Line, b.Line),
		cmp.Compare(a.Role, b.Role),
		cmp.Compare(a.Handle, b.Handle),
	)
}

// repositoryOf is the source system segment of an entity ID (D1), or "" when
// the ID does not parse.
func repositoryOf(id string) string {
	eid, err := message.ParseEntityID(id)
	if err != nil {
		return ""
	}
	return eid.System
}
