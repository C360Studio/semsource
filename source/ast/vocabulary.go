package ast

import (
	"github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semvocab/catalog/bfo"
)

// CodeNamespace is the base IRI prefix for code vocabulary terms.
const CodeNamespace = "https://semspec.dev/ontology/code/"

// AgenticNamespace is the base IRI prefix for agentic capability terms.
const AgenticNamespace = "https://semspec.dev/ontology/agentic/"

func init() {
	registerArtifactPredicates()
	registerStructurePredicates()
	registerDependencyPredicates()
	registerRelationshipPredicates()
	registerLineagePredicates()
	registerMetricPredicates()
	registerDocPredicates()
	registerCapabilityPredicates()
	registerDublinCorePredicates()
}

func registerArtifactPredicates() {
	vocabulary.Register(CodePath,
		vocabulary.WithDescription("File path relative to repo root"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"path"))

	vocabulary.Register(CodeHash,
		vocabulary.WithDescription("Content hash for change detection"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"hash"))

	vocabulary.Register(CodeLanguage,
		vocabulary.WithDescription("Programming language: go, typescript, javascript, java, python, svelte, c, cpp"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"language"))

	vocabulary.Register(CodeFramework,
		vocabulary.WithDescription("UI framework: svelte, react, vue (optional)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"framework"))

	vocabulary.Register(CodePackage,
		vocabulary.WithDescription("Package or module name"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"package"))

	vocabulary.Register(CodeType,
		vocabulary.WithDescription("Entity type: file, package, function, method, struct, interface, const, var, type, class, enum, component"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"type"))

	vocabulary.Register(CodeVisibility,
		vocabulary.WithDescription("Symbol visibility: public (exported) or private (unexported)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"visibility"))

	// Version scoping (ADR-0008 #2): the version-independent source identity and
	// the registered version. Plain string metadata — no salience weight (these
	// key cross-version correspondence, they are not retrieval-relevance signals).
	vocabulary.Register(CodeProject,
		vocabulary.WithDescription("Version-independent source identity (raw project name)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"project"))

	vocabulary.Register(CodeVersion,
		vocabulary.WithDescription("Registered version/ref qualifier of the source (e.g. v1.9.0)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"version"))

	// Salience 2.0: presence marks an exported/public symbol — the API surface
	// a consumer usually wants first. Emitted only on public symbols (see
	// entities.go), so weighting the predicate boosts exactly that set;
	// unexported internals carry no CodeExported triple → no boost. Sits just
	// below doc-comment (2.5): documented-and-public leads, then either alone.
	vocabulary.Register(CodeExported,
		vocabulary.WithDescription("Presence marks an exported (public) symbol"),
		vocabulary.WithDataType("bool"),
		vocabulary.WithIRI(CodeNamespace+"exported"),
		vocabulary.WithWeight(2.0))

	// Salience −2.0: presence marks test code — the demotion complement of the
	// exported boost. An exported TestXxx lands near neutral (+2.0 − 2.0)
	// instead of outranking the production symbol it tests; production code
	// with either boost clears it comfortably. Mirrors the superseded_by
	// magnitude (tuning knob; adjust only with graded-re-run evidence).
	vocabulary.Register(CodeTest,
		vocabulary.WithDescription("Presence marks test code (demoted in NL retrieval, still indexed)"),
		vocabulary.WithDataType("bool"),
		vocabulary.WithIRI(CodeNamespace+"test"),
		vocabulary.WithWeight(-2.0))
}

func registerStructurePredicates() {
	vocabulary.Register(CodeContains,
		vocabulary.WithDescription("Parent contains child (file → functions)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"contains"))

	vocabulary.Register(CodeBelongsTo,
		vocabulary.WithDescription("Child belongs to parent (function → file)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(bfo.Namespace+"BFO_0000176")) // BFO 2020 continuant part of
}

func registerDependencyPredicates() {
	vocabulary.Register(CodeImports,
		vocabulary.WithDescription("Import dependency path"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"imports"))

	vocabulary.Register(CodeExports,
		vocabulary.WithDescription("Exported symbol name"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"exports"))
}

func registerRelationshipPredicates() {
	// Salience 2.0: implementing an interface marks a concrete, pluggable
	// component — a high-value retrieval target ("the X implementation").
	vocabulary.Register(CodeImplements,
		vocabulary.WithDescription("Struct implements interface"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"implements"),
		vocabulary.WithWeight(2.0))

	vocabulary.Register(CodeExtends,
		vocabulary.WithDescription("Class extends superclass (TypeScript/JavaScript)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"extends"))

	vocabulary.Register(CodeEmbeds,
		vocabulary.WithDescription("Struct embeds type (Go embedding)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"embeds"))

	vocabulary.Register(CodeCalls,
		vocabulary.WithDescription("Function calls another function"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"calls"))

	vocabulary.Register(CodeReferences,
		vocabulary.WithDescription("References another code entity (type reference)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"references"))

	vocabulary.Register(CodeReturns,
		vocabulary.WithDescription("Function return type"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"returns"))

	vocabulary.Register(CodeReceiver,
		vocabulary.WithDescription("Method receiver type"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"receiver"))

	vocabulary.Register(CodeParameter,
		vocabulary.WithDescription("Function parameter type"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"parameter"))

	vocabulary.Register(CodeUses,
		vocabulary.WithDescription("Uses another code entity, as resolved by the Go type checker (not a call)"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"uses"))

	vocabulary.Register(CodeProvider,
		vocabulary.WithDescription("What resolved the entity's edges: checked (Go type checker) or hand"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"provider"))
}

func registerLineagePredicates() {
	// Version lineage (ADR-0008 #2). supersedes / superseded_by are directional
	// entity-ID relationships (inverse of each other); change carries the
	// changed/unchanged classification of the pair.
	vocabulary.Register(CodeSupersedes,
		vocabulary.WithDescription("Newer entity supersedes the older corresponding entity across versions"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"supersedes"))

	// Historical demotion (ADR-0008 #3): SIGNED salience (gh#441 / beta.130).
	// Presence of superseded_by means "a newer version of this exact symbol
	// exists" → this entity is not the current one, so demote it below its
	// un-superseded (current) sibling. "Current" is emergent — the version that
	// carries NO superseded_by stays neutral and floats on top; no explicit
	// current marker is needed. A negative weight is a bounded reorder, never an
	// exclusion, so historical versions stay retained and queryable. -2.0 mirrors
	// the task-#38 exported boost so a historical-but-exported symbol lands near
	// neutral rather than below undocumented noise (tuning knob; see design D2).
	vocabulary.Register(CodeSupersededBy,
		vocabulary.WithDescription("Older entity is superseded by the newer corresponding entity across versions"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(CodeNamespace+"supersededBy"),
		vocabulary.WithWeight(-2.0))

	vocabulary.Register(CodeLineageChange,
		vocabulary.WithDescription("Whether the symbol changed across the corresponding pair: changed or unchanged"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"lineageChange"))
}

func registerMetricPredicates() {
	vocabulary.Register(CodeLines,
		vocabulary.WithDescription("Source line count"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(CodeNamespace+"lines"))

	vocabulary.Register(CodeStartLine,
		vocabulary.WithDescription("Starting line number in source file"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(CodeNamespace+"startLine"))

	vocabulary.Register(CodeEndLine,
		vocabulary.WithDescription("Ending line number in source file"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(CodeNamespace+"endLine"))

	vocabulary.Register(CodeComplexity,
		vocabulary.WithDescription("Cyclomatic complexity score"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(CodeNamespace+"complexity"))
}

func registerDocPredicates() {
	// Salience gradient (max-over-predicates → 3.0×weight added to the rank
	// score, a secondary nudge): a documented symbol is the canonical, intent-
	// explained one (2.5); a rendered signature marks a callable API surface
	// (1.5). Together they float documented callables above bare const/var/
	// metadata-only entities, which carry no weighted predicate (salience 0).
	vocabulary.Register(CodeDocComment,
		vocabulary.WithDescription("Documentation comment text"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"docComment"),
		vocabulary.WithWeight(2.5))

	vocabulary.Register(CodeSignature,
		vocabulary.WithDescription("Rendered source-language signature for semantic search"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(CodeNamespace+"signature"),
		vocabulary.WithWeight(1.5))

	// No weight, label or alias: a literal is looked up by exact value only and
	// must never enter ranking or name text (go-literal-search D4).
	for p := range LiteralPartitions {
		vocabulary.Register(literalPartition(p),
			vocabulary.WithDescription("A string literal or normalized struct tag key the symbol's declaration holds, in one hash partition"),
			vocabulary.WithDataType("string"),
			vocabulary.WithIRI(CodeNamespace+"literal"))
	}
}

func registerCapabilityPredicates() {
	// Salience 3.0 (top of the band): a declared agentic capability is the most
	// salient functional unit in this ecosystem — when it matches a query it
	// should lead. name + description both mark it (max, so either suffices).
	vocabulary.Register(CodeCapabilityName,
		vocabulary.WithDescription("Agentic capability identifier"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(AgenticNamespace+"name"),
		vocabulary.WithWeight(3.0))

	vocabulary.Register(CodeCapabilityDescription,
		vocabulary.WithDescription("Human-readable capability description"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(AgenticNamespace+"description"),
		vocabulary.WithWeight(3.0))

	vocabulary.Register(CodeCapabilityTools,
		vocabulary.WithDescription("Tools this code provides or uses"),
		vocabulary.WithDataType("json"),
		vocabulary.WithIRI(AgenticNamespace+"tools"))

	vocabulary.Register(CodeCapabilityInputs,
		vocabulary.WithDescription("Expected input types for the capability"),
		vocabulary.WithDataType("json"),
		vocabulary.WithIRI(AgenticNamespace+"inputs"))

	vocabulary.Register(CodeCapabilityOutputs,
		vocabulary.WithDescription("Expected output types from the capability"),
		vocabulary.WithDataType("json"),
		vocabulary.WithIRI(AgenticNamespace+"outputs"))
}

func registerDublinCorePredicates() {
	// WithAlias(AliasTypeLabel) is load-bearing: the framework registers
	// dc.terms.title as a label predicate (vocabulary/labels.go), and
	// vocabulary.Register OVERWRITES rather than merges. Re-registering without
	// the label alias would drop it from DiscoverLabelPredicates(), which is what
	// graph-index keys the NAME_INDEX on — silently breaking graph.query.byName
	// symbol resolution AND graph-index readiness (its ready signal is a non-empty
	// NAME_INDEX). Priority 1 matches the framework's title salience.
	vocabulary.Register(DcTitle,
		vocabulary.WithDescription("Human-readable entity name"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI("http://purl.org/dc/terms/title"),
		vocabulary.WithAlias(vocabulary.AliasTypeLabel, 1))

	vocabulary.Register(DcCreated,
		vocabulary.WithDescription("Creation timestamp"),
		vocabulary.WithDataType("datetime"),
		vocabulary.WithIRI("http://purl.org/dc/terms/created"))

	vocabulary.Register(DcModified,
		vocabulary.WithDescription("Last modification timestamp"),
		vocabulary.WithDataType("datetime"),
		vocabulary.WithIRI("http://purl.org/dc/terms/modified"))
}
