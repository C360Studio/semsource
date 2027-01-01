package sourcemanifest

import (
	"strings"
	"time"

	"github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const (
	// statusReportSubject is the internal NATS subject for source status reports.
	statusReportSubject = "semsource.internal.status"

	// statusQuerySubject is the NATS subject for on-demand status queries. Add
	// replies and source handles name it as status_subject.
	statusQuerySubject = "graph.query.status"

	// predicatesQuerySubject is the NATS subject for on-demand predicate schema queries.
	predicatesQuerySubject = "graph.query.predicates"
)

// Phase constants for aggregate ingestion status.
const (
	PhaseSeeding  = "seeding"
	PhaseReady    = "ready"
	PhaseDegraded = "degraded"
)

// Source phase constants.
const (
	SourcePhaseIngesting = "ingesting"
	SourcePhaseWatching  = "watching"
	SourcePhaseIdle      = "idle"
	SourcePhaseErrored   = "errored"
)

// Predicate role constants.
const (
	RoleIdentity     = "identity"
	RoleContent      = "content"
	RoleLocation     = "location"
	RoleRelationship = "relationship"
	RoleMetric       = "metric"
	RoleMetadata     = "metadata"
)

// SourceStatusReport is the internal message published by source components
// to semsource.internal.status after initial ingest and periodically. The
// definition lives in internal/sourcestatus — the ONE shared wire type both
// producers and this aggregator use, so a field added on the producer side
// can never be silently dropped here (#188).
type SourceStatusReport = sourcestatus.Report

// statusAggregator tracks per-source status reports and determines the
// aggregate ingestion phase.
type statusAggregator struct {
	reports       map[string]*SourceStatusReport // instance_name → latest report
	expectedCount int
	degraded      bool // set by markDegraded, sticky until allReported
	// empty is set when the boot is known to run no source, so there is no
	// report to wait for. A zero expectedCount alone means the count is unknown.
	empty bool
}

func newStatusAggregator(expectedCount int) *statusAggregator {
	return &statusAggregator{
		reports:       make(map[string]*SourceStatusReport),
		expectedCount: expectedCount,
	}
}

// update records a status report and returns the current aggregate status.
func (a *statusAggregator) update(report *SourceStatusReport) {
	a.reports[report.InstanceName] = report
}

// toSourceError converts the internal report's error (seedsup.Error, what
// producers hold) into the externally served payload's typed SourceError.
// The conversion is the deliberate boundary between the internal shared
// contract and the registered StatusPayload envelope.
func toSourceError(e *seedsup.Error) *SourceError {
	if e == nil {
		return nil
	}
	return &SourceError{
		Code:      SourceErrorCode(e.Code),
		Message:   e.Message,
		Timestamp: e.Timestamp,
	}
}

// buildStatus constructs a StatusPayload from the current aggregated state.
func (a *statusAggregator) buildStatus(namespace string) *StatusPayload {
	sources := make([]SourceStatus, 0, len(a.reports))
	var totalEntities int64

	for _, r := range a.reports {
		sources = append(sources, SourceStatus{
			InstanceName:      r.InstanceName,
			SourceType:        r.SourceType,
			Phase:             r.Phase,
			EntityCount:       r.EntityCount,
			OfferedTotal:      r.OfferedTotal,
			DeliveredTotal:    r.DeliveredTotal,
			LostTotal:         r.LostTotal,
			SeedLost:          r.SeedLost,
			FilesParsed:       r.FilesParsed,
			BodiesOffloaded:   r.BodiesOffloaded,
			BoundariesSkipped: r.BoundariesSkipped,
			ObjectsSkipped:    r.ObjectsSkipped,
			IDCollisions:      r.IDCollisions,
			ErrorCount:        r.ErrorCount,
			TypeCounts:        r.TypeCounts,
			Backpressure:      r.Backpressure,
			DocLinks:          r.DocLinks,
			Submodules:        r.Submodules,
			HeadCommit:        r.HeadCommit,
			LastFetchAt:       r.LastFetchAt,
			LastError:         toSourceError(r.LastError),
		})
		totalEntities += r.EntityCount
	}

	// Ready means SEEDED, not merely started: every expected source must have
	// reported AND be past its initial seed (watching/idle). Components report
	// "ingesting" at Start, so all-reported alone is exactly the mid-seed
	// window the documented consumer gate must not pass (audit 2026-07-19,
	// honest-readiness-and-errors). An errored source degrades the aggregate
	// even when everything has reported (the old else-if made that branch
	// unreachable once reports were in).
	// A seed that completed with loss degrades the aggregate and holds it
	// there. Setting the flag (rather than only testing the reports) keeps the
	// phase at degraded through a re-seed window, where allSeeded is briefly
	// false and the phase would otherwise read as plain "seeding" while the
	// graph is still missing everything the lossy pass dropped.
	if a.anySeedLoss() {
		a.degraded = true
	}
	phase := PhaseSeeding
	switch {
	case a.allSeeded() && !a.anyErrored() && !a.anySeedLoss():
		phase = PhaseReady
		// A seed-timeout degradation is transient: if every source finished
		// its seed cleanly afterwards, ready is the truthful answer. The same
		// applies to loss — a clean re-pass reports seed_lost 0, which clears
		// the flag here even though lifetime loss can never fall back.
		a.degraded = false
	case a.degraded || a.anyErrored():
		phase = PhaseDegraded
	}

	return &StatusPayload{
		Namespace:     namespace,
		Phase:         phase,
		Sources:       sources,
		TotalEntities: totalEntities,
		Timestamp:     time.Now(),
	}
}

// allReported returns true when all expected sources have reported.
func (a *statusAggregator) allReported() bool {
	if a.empty {
		return true
	}
	if a.expectedCount <= 0 {
		return len(a.reports) > 0
	}
	return len(a.reports) >= a.expectedCount
}

// allSeeded returns true when all expected sources have reported AND every
// reported source is past its initial seed (watching or idle).
func (a *statusAggregator) allSeeded() bool {
	if !a.allReported() {
		return false
	}
	for _, r := range a.reports {
		if r.Phase != SourcePhaseWatching && r.Phase != SourcePhaseIdle {
			return false
		}
	}
	return true
}

// anyErrored returns true when any reported source is in the errored phase.
func (a *statusAggregator) anyErrored() bool {
	for _, r := range a.reports {
		if r.Phase == SourcePhaseErrored {
			return true
		}
	}
	return false
}

// anySeedLoss reports whether any source's most recently completed seed pass
// lost entities it had offered for publication.
//
// This keys on SeedLost, deliberately NOT on ErrorCount. ErrorCount is a sum:
// every source folds publisher loss into it, ast-source adds parse failures
// and git-source adds watch errors. Degrading on that would put any corpus
// containing a single unparseable file into a permanent degraded state, and a
// phase that is always degraded carries no more information than one that is
// never degraded. Parse failure and delivery loss are different claims: an
// unparseable file produced no entities and cost the graph nothing it was
// promised, while a lost entity is a hole in a corpus the gate called complete.
//
// It also keys on SeedLost rather than LostTotal because the publisher's
// lifetime counters are monotonic — LostTotal can never fall back, so a
// degraded phase derived from it could never clear.
func (a *statusAggregator) anySeedLoss() bool {
	for _, r := range a.reports {
		if r.SeedLost > 0 {
			return true
		}
	}
	return false
}

// markDegraded forces the aggregate to degraded phase (used on seed timeout).
func (a *statusAggregator) markDegraded(namespace string) *StatusPayload {
	a.degraded = true
	return a.buildStatus(namespace)
}

// remove drops a deregistered source's record so it stops appearing in status
// (the audit found removed sources reported as phantom "watching" entries
// forever). The expected count decrements with it — a removal means the
// operator no longer expects that source — floored at zero so allReported
// degenerates gracefully to "any source reported".
func (a *statusAggregator) remove(instanceName string) bool {
	if _, ok := a.reports[instanceName]; !ok {
		return false
	}
	delete(a.reports, instanceName)
	if a.expectedCount > 0 {
		a.expectedCount--
	}
	return true
}

// sourcePredicates maps source types to predicate prefixes.
var sourcePredicatePrefixes = map[string][]string{
	"ast":    {"code.", "dc.", "agentic."},
	"git":    {"source.git."},
	"docs":   {"source.doc."},
	"config": {"source.config."},
	"url":    {"source.web."},
	"image":  {"source.media."},
	"video":  {"source.media."},
	"audio":  {"source.media."},
}

// buildPredicateSchema constructs a PredicateSchemaPayload from the vocabulary registry.
func buildPredicateSchema(sourceTypes []string) *PredicateSchemaPayload {
	allPredicates := vocabulary.ListRegisteredPredicates()

	schemas := make([]SourcePredicateSchema, 0, len(sourceTypes))
	for _, srcType := range sourceTypes {
		prefixes := sourcePredicatePrefixes[srcType]
		if len(prefixes) == 0 {
			continue
		}

		var descriptors []PredicateDescriptor
		for _, pred := range allPredicates {
			if !matchesPrefixes(pred, prefixes) {
				continue
			}
			meta := vocabulary.GetPredicateMetadata(pred)
			desc := ""
			dataType := "string"
			if meta != nil {
				desc = meta.Description
				if meta.DataType != "" {
					dataType = meta.DataType
				}
			}
			descriptors = append(descriptors, PredicateDescriptor{
				Name:        pred,
				Description: desc,
				DataType:    dataType,
				Role:        predicateRole(pred),
			})
		}

		schemas = append(schemas, SourcePredicateSchema{
			SourceType: srcType,
			Predicates: descriptors,
		})
	}

	return &PredicateSchemaPayload{
		Sources:   schemas,
		Timestamp: time.Now(),
	}
}

func matchesPrefixes(name string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// predicateRole classifies a predicate into a semantic role for consumers.
func predicateRole(name string) string {
	// Explicit overrides for predicates where pattern matching is ambiguous.
	if role, ok := explicitRoles[name]; ok {
		return role
	}
	// Pattern-based classification.
	return patternRole(name)
}

// explicitRoles maps specific predicates to their semantic roles.
var explicitRoles = map[string]string{
	// Location predicates
	ast.CodePath:          RoleLocation,
	source.DocFilePath:    RoleLocation,
	source.ConfigFilePath: RoleLocation,
	source.MediaFilePath:  RoleLocation,
	source.WebURL:         RoleLocation,
	ast.CodeStartLine:     RoleLocation,
	ast.CodeEndLine:       RoleLocation,

	// Identity predicates
	ast.DcTitle:             RoleIdentity,
	ast.CodeType:            RoleIdentity,
	ast.CodePackage:         RoleIdentity,
	ast.CodeVisibility:      RoleIdentity,
	ast.CodeLanguage:        RoleIdentity,
	ast.CodeFramework:       RoleIdentity,
	source.DocType:          RoleIdentity,
	source.WebType:          RoleIdentity,
	source.RepoType:         RoleIdentity,
	source.MediaType:        RoleIdentity,
	source.GitCommitSHA:     RoleIdentity,
	source.GitAuthorName:    RoleIdentity,
	source.GitAuthorEmail:   RoleIdentity,
	source.GitBranchName:    RoleIdentity,
	source.GitCommitSubject: RoleIdentity,
	source.ConfigModulePath: RoleIdentity,
	source.ConfigPkgName:    RoleIdentity,

	// Content predicates
	source.DocContent:             RoleContent,
	ast.CodeDocComment:            RoleContent,
	source.MediaVisionDescription: RoleContent,
	source.MediaVisionText:        RoleContent,

	// Relationship predicates that don't match the pattern
	source.ConfigRequires:      RoleRelationship,
	source.ConfigDepends:       RoleRelationship,
	source.ConfigContains:      RoleRelationship,
	source.ConfigDeclares:      RoleRelationship,
	source.GitCommitAuthoredBy: RoleRelationship,
	source.GitCommitTouches:    RoleRelationship,
	source.MediaKeyframeOf:     RoleRelationship,
	source.MediaKeyframe:       RoleRelationship,
}

// patternRole classifies predicates by their dotted-notation category segment.
func patternRole(name string) string {
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		return RoleMetadata
	}

	category := parts[len(parts)-2]
	switch category {
	case "relationship", "structure", "dependency":
		return RoleRelationship
	case "metric":
		return RoleMetric
	}

	// Check by second segment (domain.category.property pattern)
	if len(parts) >= 3 {
		switch parts[1] {
		case "relationship", "structure", "dependency":
			return RoleRelationship
		case "metric":
			return RoleMetric
		}
	}

	return RoleMetadata
}
