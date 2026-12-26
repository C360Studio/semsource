package graph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"

	"github.com/c360studio/semsource/entityid"
	sourcevocab "github.com/c360studio/semsource/source/vocabulary"
)

// LifecycleTriggerSubject is the NATS request/reply subject that runs the
// staleness lifecycle pass (entity-staleness spec, design D2/D4), served by
// processor/supersession. The pass never guesses scope: every caller states
// org+systems (and, when a filesystem check applies, a root path) explicitly
// in a LifecycleRunRequest.
const LifecycleTriggerSubject = "graph.lifecycle.run"

// Reason values for the entity.lifecycle.stale marker (source/vocabulary).
// Duplicated here as untyped string constants (rather than importing
// source/vocabulary) to avoid entangling this wire-contract package with the
// predicate registry; callers may use either.
const (
	LifecycleReasonFileDeleted   = "file_deleted"
	LifecycleReasonSourceRemoved = "source_removed"
	LifecycleReasonPathMissing   = "path_missing"
	// LifecycleReasonPassageRemoved marks a passage whose parent document
	// still exists but no longer has that passage — the document shrank. It
	// needs its own reason because no filesystem check can detect it: the
	// passage carries the path of a file that is still present.
	LifecycleReasonPassageRemoved = "passage_removed"
	// LifecycleReasonKeyframeRemoved marks a keyframe whose video still
	// exists but whose latest successful extraction no longer yields it: the
	// video was edited. Like a removed passage, no filesystem check can see
	// it, since the keyframe carries the path of a video that is present.
	LifecycleReasonKeyframeRemoved = "keyframe_removed"
	// LifecycleReasonSymbolRemoved marks a code symbol whose file still
	// exists but whose declared parent (the file, or a class or other
	// container in it) no longer lists it: the symbol was deleted from the
	// file. The symbol carries the path of a file that is present, so only
	// the containment edges show it (#458).
	LifecycleReasonSymbolRemoved = "symbol_removed"
	// LifecycleReasonDeclarationRemoved marks a config entity (a dependency,
	// POM module, base image or a renamed-away root) whose manifest still
	// exists but whose latest successful parse no longer declares it. The
	// entity carries the path of a manifest that is present, so only the
	// manifest entity's declaration listing shows it (#421).
	LifecycleReasonDeclarationRemoved = "declaration_removed"
)

// lifecycleTriggerTimeout bounds one request/reply round trip to the
// lifecycle service. The reply comes once the request is validated and
// queued, not when the pass finishes; the bound is generous because callers
// fire this off a background goroutine.
const lifecycleTriggerTimeout = 30 * time.Second

// LifecycleRunRequest triggers one lifecycle pass scoped to Org+Systems
// (entity-ID org and system segments — see entityid.Build).
//
// The pass needs some way to decide whether an entity's backing artifact is
// still there, and takes one of three:
//
//   - RootPath set — a filesystem liveness check. Entities whose path
//     predicate resolves to a now-missing file under RootPath are marked with
//     Reason; entities previously marked whose file has reappeared are cleared.
//   - Absent set — the caller states which paths are gone, for artifacts that
//     are not files. See Absent.
//   - Neither — no liveness check at all: every in-scope entity is marked with
//     Reason unconditionally. This is the remove_source shape, correct only
//     when the source itself is gone, not merely one artifact.
type LifecycleRunRequest struct {
	Org      string   `json:"org"`
	Systems  []string `json:"systems"`
	RootPath string   `json:"root_path,omitempty"`
	Reason   string   `json:"reason"`

	// Absent is the caller's own answer to the liveness question, for sources
	// whose artifacts are not files and cannot be stat-ed — an object store
	// tells nobody what it holds except by being listed. A non-nil Absent
	// names every path the caller's COMPLETED enumeration found to be gone;
	// every other in-scope path is treated as present, which is what lets a
	// reappeared artifact clear its marker on the same pass. With ChangesOnly
	// it names only the paths newly gone instead; see ChangesOnly.
	//
	// It is mutually exclusive with RootPath: two liveness oracles disagreeing
	// silently is worse than a rejected request.
	//
	// Deliberately without omitempty. An empty non-nil Absent is a real and
	// safe assertion — "my listing completed and nothing is missing" — while a
	// nil one alongside an empty RootPath is the remove_source shape that
	// marks everything in scope. omitempty would collapse the first into the
	// second and retract a whole corpus on a pass that found nothing wrong.
	Absent []string `json:"absent"`

	// Owner is the LifecycleOwner key of the root (or bucket) whose liveness
	// this request answers for. Only in-scope entities whose owner fact
	// (source.lifecycle.owner) equals it are judged. A system slug is shared by
	// every root configured with the same project, so without it one root's
	// sweep would stat another root's artifacts in the wrong directory and mark
	// live entities stale (#286). Required whenever RootPath or Absent is set.
	Owner string `json:"owner,omitempty"`

	// Deleted lists the root-relative, slash-separated paths (file or
	// directory) watch-delete events observed. Valid only with Reason
	// file_deleted and RootPath. With it, the pass chooses each missing path's
	// reason: file_deleted at or under a named path (also replacing an earlier
	// pass's path_missing), path_missing for any other missing path (#458 D1).
	// The newest pending request that differs only here absorbs a new one's
	// paths, so a burst of deletes stays one pass.
	Deleted []string `json:"deleted,omitempty"`

	// LinksOnly asks for a pass that judges no entity and only runs the doc
	// linker over the authority (one-shot-relationship-links D4): a source
	// indexed once may never go stale, yet its passages still link. It carries
	// only Org; a Reason, Systems, RootPath, Absent, Owner or Deleted refuses it.
	LinksOnly bool `json:"links_only,omitempty"`

	// ChangesOnly makes Absent and Present a change set rather than a full
	// one (#891): Absent names the paths newly gone and Present the paths that
	// came back, and a path named in neither follows its document's current
	// marker (gone when it carries file_deleted or path_missing, present when it
	// carries neither, untouched without a document). A full set grows with a
	// source's deletion history; a change set grows only with what the graph
	// has not yet been seen to take. It needs a non-nil Absent, an Owner and
	// reason file_deleted, and refuses RootPath and Deleted.
	ChangesOnly bool `json:"changes_only,omitempty"`

	// Present lists the paths that came back, valid only with ChangesOnly.
	Present []string `json:"present,omitempty"`

	// SeedSweep marks the one sweep a config or media source sends for a root
	// after its seed. Nothing repeats that sweep, so its pass also runs again,
	// within the usual attempts, when it fails transiently. Sweeps that recur
	// leave it unset.
	SeedSweep bool `json:"seed_sweep,omitempty"`
}

// LinksOnlyRequest is the one links-only request shape for org.
func LinksOnlyRequest(org string) LifecycleRunRequest {
	return LifecycleRunRequest{Org: org, LinksOnly: true}
}

// LifecycleOwner returns the owner key a source writes on the entities one of
// its roots produces, and sends in that root's lifecycle requests:
// "<instance>/<first 12 hex of sha256(root)>". The instance separates two
// sources at one root (repo expansion gives AST and docs the same path); the
// digest separates the roots of one multi-root instance and keeps local paths
// out of graph facts. root must be canonical for the source — an absolute
// filesystem path, or the bucket name for an object store — since the same
// root spelled two ways yields two owners.
func LifecycleOwner(instance, root string) string {
	sum := sha256.Sum256([]byte(root))
	return instance + "/" + hex.EncodeToString(sum[:6])
}

// LifecycleOwnerTriple is the owner fact for subject.
func LifecycleOwnerTriple(subject, owner string, ts time.Time) message.Triple {
	return message.Triple{
		Subject: subject, Predicate: sourcevocab.EntityLifecycleOwner, Object: owner,
		Source: entityid.PlatformSemsource, Timestamp: ts, Confidence: 1.0,
	}
}

// LifecycleRunResponse answers a lifecycle request. The pass itself runs
// later, queued in the staleness service, so a trigger reply carries only
// Accepted: it means the request was valid and queued, not that the pass is
// done. A pass that later fails is reported in that service's logs. The count
// fields stay for compatibility and are zero in a trigger reply.
type LifecycleRunResponse struct {
	Accepted bool `json:"accepted"` // the request was valid and is queued

	Entities int `json:"entities"` // in-scope entities considered
	Paths    int `json:"paths"`    // distinct paths stat-checked (0 when RootPath is empty)
	Marked   int `json:"marked"`   // entities newly marked stale
	Cleared  int `json:"cleared"`  // entities whose marker was cleared
}

// PublishLifecycleTrigger sends req to the lifecycle pass over client and
// waits for the staleness service to accept it. Success means the request was
// valid and is queued, not that the pass has run: a pass that later fails is
// reported only in that service's logs. An error means the request was refused
// (invalid, or the queue was full) or never answered. Callers send this from a
// background goroutine and treat an error as a soft miss — a missing or
// not-yet-ready lifecycle responder degrades staleness marking, it does not
// fail source ingestion.
func PublishLifecycleTrigger(ctx context.Context, client *natsclient.Client, req LifecycleRunRequest) (*LifecycleRunResponse, error) {
	if client == nil {
		return nil, fmt.Errorf("publish lifecycle trigger: nil NATS client")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal lifecycle trigger: %w", err)
	}
	reply, err := client.RequestClassified(ctx, LifecycleTriggerSubject, data, lifecycleTriggerTimeout)
	if err != nil {
		return nil, err
	}
	return decodeLifecycleTriggerReply(reply)
}

// decodeLifecycleTriggerReply decodes a lifecycle trigger reply. A reply that
// does not say accepted is an error: only an accepted request is queued.
func decodeLifecycleTriggerReply(reply []byte) (*LifecycleRunResponse, error) {
	var resp LifecycleRunResponse
	if err := json.Unmarshal(reply, &resp); err != nil {
		return nil, fmt.Errorf("decode lifecycle trigger response: %w", err)
	}
	if !resp.Accepted {
		return nil, fmt.Errorf("lifecycle trigger reply did not accept the request")
	}
	return &resp, nil
}
