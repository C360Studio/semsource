package supersession

import (
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// A manifest's declarations are judged against the one entity whose ID the
// source derives from the manifest's path alone (#421 D1). A module, package
// or project root is named by the file's contents, so a rename leaves the old
// root listing what it declared; its edges are never evidence of current
// membership.
const (
	configDomain       = "config"
	manifestEntityType = "manifest"
)

// isManifestEntity reports whether id is a config manifest entity.
func isManifestEntity(id string) bool {
	domain, entityType := entityid.Parts(id)
	return domain == configDomain && entityType == manifestEntityType
}

// isDeclaredConfig reports whether an entity is one a manifest declares: a
// config entity judged by its manifest's path, other than the manifest
// entity itself, which keeps the path rule.
func isDeclaredConfig(entity gtypes.EntityState) bool {
	return tripleString(entity.Triples, source.ConfigFilePath) != "" && !isManifestEntity(entity.ID)
}

// manifestListing returns the IDs the manifest entity of one path group
// declares; ok is false when the pass did not see that manifest entity, which
// is no evidence either way. An empty listing is evidence: the latest parse
// declared nothing else.
func manifestListing(group []gtypes.EntityState) (map[string]bool, bool) {
	for i := range group {
		if !isManifestEntity(group[i].ID) {
			continue
		}
		listed := make(map[string]bool)
		for _, tr := range group[i].Triples {
			if tr.Predicate != source.ConfigDeclares {
				continue
			}
			if id, ok := tr.Object.(string); ok && id != "" {
				listed[id] = true
			}
		}
		return listed, true
	}
	return nil, false
}

// judgeDeclared appends a declared config entity's action: unlisted takes
// declaration_removed, replacing a filesystem reason; listed and marked is
// cleared; without the manifest entity nothing changes. A marker is written
// only when it differs. The caller has already kept source_removed.
func judgeDeclared(entity gtypes.EntityState, listed map[string]bool, haveManifest bool, toMark []message.Triple, toClear []string) ([]message.Triple, []string) {
	switch {
	case !haveManifest:
	case !listed[entity.ID]:
		if staleReason(entity.Triples) != graph.LifecycleReasonDeclarationRemoved {
			toMark = append(toMark, staleTriple(entity.ID, graph.LifecycleReasonDeclarationRemoved))
		}
	case isMarkedStale(entity.Triples):
		toClear = append(toClear, entity.ID)
	}
	return toMark, toClear
}
