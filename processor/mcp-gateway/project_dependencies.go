package mcpgateway

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	gtypes "github.com/c360studio/semengine/graph"
	semtypes "github.com/c360studio/semengine/pkg/types"

	"github.com/c360studio/semsource/graph/prefixlist"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const (
	// maxProjects and maxProjectDependencies bound one dependencies_of reply;
	// its counts say what they cut.
	maxProjects            = 10
	maxProjectDependencies = 100
	// shortcut: at most 5,000 entities of each listed type are read, and more
	// is an error; upgrade when a deployment holds more manifests.
	maxProjectsRead = 5000
	// dependencyBatch is how many dependency entities one batch request reads,
	// so the reply of a long manifest fits a message.
	dependencyBatch = 200

	batchSubject = "graph.query.batch"

	dependencyType = "dependency"

	indexedOnlyNote = "Indexed declarations only. Ingest may be incomplete."
	noProjectNote   = "No matching project found in this read."
	noneNote        = "No direct dependencies recorded."
)

// manifestKind is how the config handler records one kind of manifest: the type
// of its project entity, the edge from it to each dependency, and the part of a
// project's name an agent may use alone.
type manifestKind struct {
	name        string
	projectType string
	edge        string
	shortName   func(string) string
	limits      string
}

// manifestKinds holds the manifests that stand for a project, by file name. The
// file name also tells a Go module from a Maven <module>, which is stored under
// the same type with no dependencies.
var manifestKinds = map[string]manifestKind{
	"go.mod": {"go", "gomod", source.ConfigRequires, goShortName,
		"Go: replace and exclude are not read."},
	"package.json": {"npm", "package", source.ConfigDepends, afterLast("/"),
		"npm: only dependencies and devDependencies are read."},
	"pom.xml": {"maven", "project", source.ConfigRequires, afterLast(":"),
		"Maven: parent and dependencyManagement entries are not read."},
	"build.gradle": {"gradle", "project", source.ConfigRequires, func(s string) string { return s },
		"Gradle: only group:name coordinates that start a line of a dependencies block are read; constraints, " +
			"other modules of the build (project(':x')), version-catalog entries (libs.x) and applied scripts are not."},
}

func afterLast(sep string) func(string) string {
	return func(s string) string { return s[strings.LastIndex(s, sep)+1:] }
}

// goShortName is a module path's last element, before a major-version suffix.
func goShortName(module string) string {
	if dir, last := path.Split(module); dir != "" && isMajorVersion(last) {
		module = strings.TrimSuffix(dir, "/")
	}
	return path.Base(module)
}

// projectDependencies is one project's answer. Total counts its direct
// dependencies, Shown those listed, and Indirect Go's indirect ones, which are
// never listed.
type projectDependencies struct {
	Project      string          `json:"project,omitempty"`
	Repository   string          `json:"repository"`
	Kind         string          `json:"kind"`
	DeclaredIn   string          `json:"declared_in"`
	ID           string          `json:"id"`
	Total        int             `json:"total"`
	Shown        int             `json:"shown"`
	Indirect     int             `json:"indirect,omitempty"`
	Note         string          `json:"note,omitempty"`
	Dependencies []dependencyRow `json:"dependencies"`

	kind     manifestKind
	declared []string // what the manifest names
	edges    []string // the dependencies the project names
	targets  []string // the dependencies both name
}

type dependencyRow struct {
	Name       string `json:"name"`
	Version    string `json:"version,omitempty"`
	Scope      string `json:"scope,omitempty"`
	Classifier string `json:"classifier,omitempty"`
	Type       string `json:"type,omitempty"`
}

type dependenciesResult struct {
	Projects        []projectDependencies `json:"projects"`
	ProjectsMatched int                   `json:"projects_matched"`
	Note            string                `json:"note"`
}

// dependenciesOf answers what the projects asked names declare. It searches and
// ranks nothing, and any incomplete read is an error: a list that may be short
// for a reason other than its stated limits is never returned.
func (c *Component) dependenciesOf(ctx context.Context, asked string) (*dependenciesResult, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	projects, err := c.matchingProjects(ctx, strings.TrimSpace(asked))
	if err != nil {
		return nil, err
	}
	result := &dependenciesResult{ProjectsMatched: len(projects), Projects: projects[:min(len(projects), maxProjects)]}
	notes := []string{indexedOnlyNote}
	if len(projects) == 0 {
		notes = append(notes, noProjectNote)
	}
	var ids []string
	for i := range result.Projects {
		p := &result.Projects[i]
		if p.targets, err = currentDependencies(p.declared, p.edges); err != nil {
			return nil, fmt.Errorf("%s in %s: %w", p.DeclaredIn, p.Repository, err)
		}
		ids = append(ids, p.targets...)
		if !slices.Contains(notes, p.kind.limits) {
			notes = append(notes, p.kind.limits)
		}
	}
	result.Note = strings.Join(notes, " ")
	entities, err := c.readEntities(ctx, ids)
	if err != nil {
		return nil, err
	}
	room := maxProjectDependencies
	for i := range result.Projects {
		p := &result.Projects[i]
		if err := p.fill(entities, room); err != nil {
			return nil, err
		}
		room -= p.Shown
	}
	return result, nil
}

// fill counts p's dependencies and lists its first room direct ones by name.
func (p *projectDependencies) fill(entities map[string]gtypes.EntityState, room int) error {
	rows := []dependencyRow{}
	for _, id := range p.targets {
		e := entities[id]
		row := dependencyRow{
			Name:       dependencyName(e),
			Version:    joinedValues(e, source.ConfigDepVersion),
			Scope:      joinedValues(e, source.ConfigDepScope),
			Classifier: joinedValues(e, source.ConfigDepClassifier),
			Type:       joinedValues(e, source.ConfigDepType),
		}
		if row.Name == "" {
			return fmt.Errorf("the dependency %s has no name", id)
		}
		if row.Scope == "" {
			row.Scope = joinedValues(e, source.ConfigDepConfiguration)
		}
		if joinedValues(e, source.ConfigDepKind) == "npm-dev" {
			row.Scope = "dev"
		}
		if joinedValues(e, source.ConfigDepIndirect) == "true" {
			p.Indirect++
			continue
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b dependencyRow) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Classifier, b.Classifier), cmp.Compare(a.Type, b.Type))
	})
	p.Total = len(rows)
	p.Dependencies = rows[:min(len(rows), room)]
	p.Shown = len(p.Dependencies)
	if p.Total == 0 {
		p.Note = noneNote
	}
	return nil
}

// matchingProjects lists the current projects asked names, in repository and
// path order.
func (c *Component) matchingProjects(ctx context.Context, asked string) ([]projectDependencies, error) {
	manifests, err := c.listConfig(ctx, "manifest")
	if err != nil {
		return nil, err
	}
	known := make(map[string]gtypes.EntityState)
	for _, entityType := range []string{"gomod", "package", "project"} {
		entities, err := c.listConfig(ctx, entityType)
		if err != nil {
			return nil, err
		}
		for _, e := range entities {
			known[e.ID] = e
		}
	}
	out := []projectDependencies{}
	for _, m := range manifests {
		file := entityTitle(m)
		kind, ok := manifestKinds[path.Base(file)]
		if !ok || isStale(m) {
			continue
		}
		declared := references(m, source.ConfigDeclares)
		at := slices.IndexFunc(declared, func(id string) bool {
			_, listed := known[id]
			return listed && entityTypeSegment(id) == kind.projectType
		})
		if at < 0 {
			continue
		}
		project := known[declared[at]]
		name := entityTitle(project)
		named := name != "" && (strings.EqualFold(asked, name) || strings.EqualFold(asked, kind.shortName(name)))
		if isStale(project) || !named && asked != file && asked != project.ID {
			continue
		}
		out = append(out, projectDependencies{
			Project: name, Repository: repositoryOf(project.ID), Kind: kind.name, DeclaredIn: file, ID: project.ID,
			kind: kind, declared: declared, edges: references(project, kind.edge),
		})
	}
	slices.SortFunc(out, func(a, b projectDependencies) int {
		return cmp.Or(cmp.Compare(a.Repository, b.Repository), cmp.Compare(a.DeclaredIn, b.DeclaredIn), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// currentDependencies returns the declared IDs that are dependencies. Each needs
// its edge from the project, or the two were read at different stages of an
// ingest. An edge that is not declared is a former declaration, which a source
// that is not watched keeps, and is left out. The manifest's list decides, so a
// stale marker on a dependency both name is not read: the pass that clears it
// has not run yet.
func currentDependencies(declared, edges []string) ([]string, error) {
	var out []string
	for _, id := range declared {
		if entityTypeSegment(id) != dependencyType {
			continue
		}
		if !slices.Contains(edges, id) {
			return nil, fmt.Errorf("the manifest declares %s, which its project does not name yet; try again once ingest has settled", id)
		}
		out = append(out, id)
	}
	return out, nil
}

// references returns the distinct entity IDs e names with predicate.
func references(e gtypes.EntityState, predicate string) []string {
	var out []string
	for _, t := range e.Triples {
		if id := objectScalar(t.Object); t.Predicate == predicate && id != "" {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// listConfig lists every config entity of one type, or fails.
func (c *Component) listConfig(ctx context.Context, entityType string) ([]gtypes.EntityState, error) {
	pattern := "*.*.*.config." + entityType + ".*"
	entities, cut, err := prefixlist.All(ctx, gatewayRequester{c}, gtypes.PrefixQueryRequest{Pattern: pattern}, pattern,
		func(id string) (bool, error) { return semtypes.MatchEntityIDPattern(pattern, id) }, maxProjectsRead)
	if err != nil {
		return nil, fmt.Errorf("list config.%s entities: %w", entityType, withCode(err))
	}
	if cut {
		return nil, fmt.Errorf("more than %d config.%s entities are indexed, too many to answer from a whole list", maxProjectsRead, entityType)
	}
	return entities, nil
}

// readEntities reads every one of ids, which are distinct, exactly once, or fails.
func (c *Component) readEntities(ctx context.Context, ids []string) (map[string]gtypes.EntityState, error) {
	out := make(map[string]gtypes.EntityState, len(ids))
	for batch := range slices.Chunk(ids, dependencyBatch) {
		data, err := json.Marshal(gtypes.EntityBatchRequest{IDs: batch})
		if err != nil {
			return nil, fmt.Errorf("marshal dependency read: %w", err)
		}
		raw, err := c.request(ctx, batchSubject, data)
		if err != nil {
			return nil, fmt.Errorf("read dependencies: %w", withCode(err))
		}
		var reply gtypes.EntityBatchResponse
		if err := json.Unmarshal(raw, &reply); err != nil {
			return nil, fmt.Errorf("read dependencies: unreadable reply: %w", err)
		}
		for _, e := range reply.Entities {
			if _, twice := out[e.ID]; twice || !slices.Contains(batch, e.ID) {
				return nil, fmt.Errorf("read dependencies: unexpected entity %q in the reply", e.ID)
			}
			out[e.ID] = e
		}
		for _, id := range batch {
			if _, ok := out[id]; !ok {
				return nil, fmt.Errorf("read dependencies: %s could not be read; try again once ingest has settled", id)
			}
		}
	}
	return out, nil
}
