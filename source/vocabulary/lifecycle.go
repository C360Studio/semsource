package source

import "github.com/c360studio/semengine/vocabulary"

// EntityLifecycleStale marks a retained entity whose backing source artifact
// no longer exists — the graph's staleness/retraction marker (ADR-0008's
// deferred deletion exception, entity-staleness spec). Presence-based (one
// value per entity); the value names why:
//
//   - LifecycleReasonFileDeleted   — a watched/reindexed file was deleted or renamed
//   - LifecycleReasonSourceRemoved — the owning source was deregistered (remove_source)
//   - LifecycleReasonPathMissing   — a periodic sweep found the backing path absent
//
// Registered WithWeight(-3.0), strictly below code.lineage.superseded-by's
// -2.0: a stale fact ranks under a historical-but-alive version, never above
// it. Cleared via the update lane's RemoveTriples when the artifact
// reappears — never left to coexist with a live fact.
const EntityLifecycleStale = "entity.lifecycle.stale"

// EntityLifecycleOwner names the root (or bucket) of the source that produced
// an entity, as graph.LifecycleOwner keys it. A staleness sweep judges only
// entities whose owner equals its request's owner: a shared system slug does
// not let one root's sweep judge another root's artifacts (#286).
const EntityLifecycleOwner = "source.lifecycle.owner"

// Reason values for EntityLifecycleStale.
const (
	LifecycleReasonFileDeleted   = "file_deleted"
	LifecycleReasonSourceRemoved = "source_removed"
	LifecycleReasonPathMissing   = "path_missing"
)

func init() {
	registerLifecyclePredicates()
}

func registerLifecyclePredicates() {
	vocabulary.Register(EntityLifecycleStale,
		vocabulary.WithDescription("Marks a retained entity whose source artifact no longer exists: file_deleted, source_removed, path_missing, passage_removed, keyframe_removed, symbol_removed, or declaration_removed"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"lifecycleStale"),
		vocabulary.WithWeight(-3.0))
	vocabulary.Register(EntityLifecycleOwner,
		vocabulary.WithDescription("Owner key of the source root or bucket that produced the entity; scopes staleness sweeps"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"lifecycleOwner"))
}
