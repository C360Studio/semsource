package ast

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode"

	"github.com/c360studio/semengine/message"
	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/entityid"
)

// CodeEntity represents a code artifact extracted from AST parsing.
// It provides methods to convert to graph triples for storage.
type CodeEntity struct {
	// ID is the 6-part entity identifier
	// Format: {org}.{platform}.{system}.{language}.{type}.{instance}
	ID string

	// Type classifies the code entity
	Type CodeEntityType

	// Name is the identifier (function name, type name, etc.)
	Name string

	// Path is the file path relative to repo root
	Path string

	// Package is the Go package name (or module path for TypeScript)
	Package string

	// Project is the version-independent source identity (raw project name).
	// Version is the registered version/ref qualifier (e.g. "v1.9.0"), empty for
	// version-less sources. Both are folded into the entity ID's `system` segment
	// and not recoverable from it, so they are surfaced as triples for
	// cross-version correspondence (ADR-0008 #2). Set by the ast-source component
	// from the raw watch-path config; emitted together only when Version != "".
	Project string
	Version string

	// Language indicates the source language (go, typescript, javascript)
	Language string

	// Framework indicates the UI framework (svelte, react, vue) - optional
	Framework string

	// Test marks test code its path does not show, such as a Rust
	// #[cfg(test)] module beside the code it tests.
	Test bool

	// Visibility indicates if exported
	Visibility Visibility

	// Location in source
	StartLine int
	EndLine   int
	// NameLine and NameColumn are the physical position of a Go field's name
	// (no //line adjustment), which the type checker matches a field use to
	// (go-field-entities D3). Never published.
	NameLine   int `json:"-"`
	NameColumn int `json:"-"`

	// Content hash for change detection
	Hash string

	// Documentation comment
	DocComment string

	// Signature is a rendered, language-flavored signature string
	// (e.g. "submit(item: Job): Promise<string>") suitable for embedding
	// alongside the doc comment in semantic search. Aligns with SCIP's
	// SymbolInformation.signature_documentation concept without changing
	// entity identity.
	Signature string

	// Literals are the string literals and struct tag keys the declaration
	// holds, bounded by BoundLiterals; matched exactly, never ranked.
	Literals []string
	// LiteralsDropped counts distinct values SetLiterals left out; never emitted.
	LiteralsDropped int

	// Capability metadata (extracted from doc comments)
	Capability *CapabilityInfo

	// Relationships to other entities (entity IDs)
	ContainedBy string   // parent entity ID
	Contains    []string // child entity IDs
	Imports     []string // import paths
	Implements  []string // interface entity IDs
	Extends     []string // superclass entity IDs (TypeScript/JavaScript)
	Embeds      []string // embedded type entity IDs
	Calls       []string // called function entity IDs
	References  []string // type reference entity IDs
	Returns     []string // return type entity IDs
	Receiver    string   // receiver type entity ID (for methods)
	Parameters  []string // parameter type entity IDs
	Uses        []string // checked use entity IDs (Go type checker only)

	// Provider is ProviderChecked or ProviderHand for a Go entity, empty for
	// other languages (go-type-checked-uses-trial D4).
	Provider string

	// RefFallbacks records what a parser emitted before upgrading a type
	// reference to an in-repo definition ID, so a publisher that withholds
	// that definition can restore it (see RestoreWithheld). Never published.
	RefFallbacks *RefFallbacks `json:"-"`

	// Timestamps
	IndexedAt time.Time
}

// CapabilityInfo holds capability metadata extracted from doc comments
type CapabilityInfo struct {
	// Name is the capability identifier (from @capability tag)
	Name string
	// Description is a human-readable description
	Description string
	// Tools lists tools this code provides or requires
	Tools []string
	// Inputs lists expected input types (from @requires tag)
	Inputs []string
	// Outputs lists expected output types (from @produces tag)
	Outputs []string
}

// NewCodeEntity creates a new code entity with the given parameters.
// The language and project parameters are used to construct the 6-part entity ID.
// language should be the domain name (e.g. "golang", "typescript", "java", "python", "svelte").
func NewCodeEntity(authority entityid.Authority, language, project string, entityType CodeEntityType, name, path string) *CodeEntity {
	return NewScopedCodeEntity(authority, language, project, entityType, nil, name, path)
}

// NewScopedCodeEntity is like NewCodeEntity but inserts enclosing-scope
// segments (class names, receiver types) between the path slug and the entity
// name. This disambiguates siblings sharing a name across different scopes —
// e.g. two methods named "Get" on different receivers in the same Go file,
// or methods named "submit" in two classes in one Java file would otherwise
// collide. Pass an empty scope (nil or []) for top-level entities; in that
// case the resulting ID matches NewCodeEntity exactly.
//
// The project argument is run through entityid.SystemSlug before being used as
// the system segment, which eliminates the raw-passthrough bug for callers that
// supply a canonical module path or module-cache path (e.g. "semstreams@v1.9.0")
// directly. It leaves most slugs the ast-source component pre-computes
// unchanged, but not a truncated one whose cut landed on a hyphen: the
// published segment is then entityid.CodeSystemSlug, and scopes must use that
// (#645).
func NewScopedCodeEntity(authority entityid.Authority, language, project string, entityType CodeEntityType, scope []string, name, path string) *CodeEntity {
	instance := BuildScopedInstanceID(path, scope, name, entityType)
	systemSlug := entityid.SystemSlug(project)

	return &CodeEntity{
		ID:         authority.Build(systemSlug, language, string(entityType), instance),
		Type:       entityType,
		Name:       name,
		Path:       path,
		Language:   language,
		Visibility: determineVisibility(name),
		IndexedAt:  time.Now(),
	}
}

// SanitizePathSegment converts a path to a graph-ingest-safe entity ID
// fragment: slashes and dots map to hyphens (the historical mapping every
// existing ID depends on), then entityid.SanitizeSegment enforces the full
// per-segment alphabet. Fragments the historical mapping already made valid
// pass through byte-for-byte; shapes it could not handle (SvelteKit "+page",
// "[slug]"/"(group)"/"@modal" directories, "$"-identifiers, leading "_")
// are sanitized with a deterministic hash suffix instead of producing IDs
// that graph-ingest silently rejects. Exported for reuse in hierarchy
// construction.
func SanitizePathSegment(path string) string {
	s := strings.ReplaceAll(path, "/", "-")
	s = strings.ReplaceAll(s, ".", "-")
	s = strings.TrimPrefix(s, "-")
	return entityid.SanitizeSegment(s)
}

// BuildInstanceID creates a unique instance identifier from path and name.
// Exported for use by language-specific parser packages.
func BuildInstanceID(path, name string, entityType CodeEntityType) string {
	return BuildScopedInstanceID(path, nil, name, entityType)
}

// BuildScopedInstanceID is like BuildInstanceID but inserts enclosing-scope
// segments (e.g. class names, receiver types) between the path slug and the
// entity name. Each scope segment is run through SanitizePathSegment so
// generic markers like "*", "[T]", or "Foo.Inner" produce single, valid
// graph-ingest segments. Empty scope segments are silently skipped.
//
// shortcut: scope segments are joined with "-", so the flattening is not
// injective; only crafted names that spell a sanitize hash collide (#380), and
// the ast-source ID guard keeps the first declaration and counts the rest on
// id_collisions. Upgrade to one hashed segment per scope chain (identity-
// breaking: clean storage break and reseed) when a collision is reported from
// real code or a real corpus shows scope-caused id_collisions.
func BuildScopedInstanceID(path string, scope []string, name string, entityType CodeEntityType) string {
	parts := []string{SanitizePathSegment(path)}
	for _, s := range scope {
		clean := SanitizePathSegment(s)
		if clean != "" {
			parts = append(parts, clean)
		}
	}
	if name != "" && entityType != TypeFile && entityType != TypePackage {
		parts = append(parts, entityid.SanitizeSegment(name))
	}
	return strings.Join(parts, "-")
}

// determineVisibility checks if a Go identifier is exported
func determineVisibility(name string) Visibility {
	if name == "" {
		return VisibilityPrivate
	}
	r := []rune(name)
	if len(r) > 0 && unicode.IsUpper(r[0]) {
		return VisibilityPublic
	}
	return VisibilityPrivate
}

// ComputeHash computes a SHA256 hash of the given content
func ComputeHash(content []byte) string {
	h := sha256.Sum256(content)
	return hex.EncodeToString(h[:8]) // First 8 bytes for brevity
}

// Triples converts the CodeEntity to a slice of message.Triple for graph storage.
// All semantic properties are stored as triples using vocabulary predicates.
func (e *CodeEntity) Triples() []message.Triple {
	triples := make([]message.Triple, 0, 20)
	triples = append(triples, e.identityTriples()...)
	triples = append(triples, e.capabilityTriples()...)
	triples = append(triples, e.relationshipTriples()...)
	triples = append(triples,
		message.Triple{Subject: e.ID, Predicate: DcCreated, Object: e.IndexedAt.Format(time.RFC3339)})
	return triples
}

// IndexingProfile classifies code entities for SemStreams semantic indexing.
func (e *CodeEntity) IndexingProfile() string {
	switch e.Type {
	case TypeFunction, TypeMethod, TypeStruct, TypeInterface, TypeClass,
		TypeEnum, TypeComponent, TypeConst, TypeVar, TypeType, TypeField,
		TypeTrait, TypeModule:
		return semvocab.IndexingProfileContent
	default:
		return semvocab.IndexingProfileControl
	}
}

// identityTriples returns triples for identity, classification, and location predicates.
func (e *CodeEntity) identityTriples() []message.Triple {
	triples := []message.Triple{
		{Subject: e.ID, Predicate: CodeType, Object: string(e.Type)},
		{Subject: e.ID, Predicate: DcTitle, Object: e.Name},
	}
	if e.Path != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodePath, Object: e.Path})
	}
	if e.Package != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodePackage, Object: e.Package})
	}
	// Version scoping (ADR-0008 #2): emit source identity + version together, only
	// for versioned sources. A version-less source has no sibling to correspond to,
	// so it carries neither — keeping its output byte-identical to prior behavior.
	if e.Version != "" {
		if e.Project != "" {
			triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeProject, Object: e.Project})
		}
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeVersion, Object: e.Version})
	}
	if e.Hash != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeHash, Object: e.Hash})
	}
	lang := e.Language
	if lang == "" {
		lang = "golang" // default for backward compatibility
	}
	triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeLanguage, Object: lang})
	if e.Framework != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeFramework, Object: e.Framework})
	}
	triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeVisibility, Object: string(e.Visibility)})
	// Presence-only ranking marker on exported symbols (task #38): floats the
	// public API surface above internals. Emitted only when public so its mere
	// presence carries the salience — visibility as a value can't be weighted.
	if e.Visibility == VisibilityPublic {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeExported, Object: "true"})
	}
	// Demotion complement: test code sinks below production symbols in NL
	// retrieval (exported TestXxx would otherwise ride the boost above the
	// very code it tests — the audit's code_search failure mode).
	if e.Test || IsTestPath(e.Path) {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeTest, Object: "true"})
	}
	if e.StartLine > 0 {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeStartLine, Object: e.StartLine})
	}
	if e.EndLine > 0 {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeEndLine, Object: e.EndLine})
	}
	if e.StartLine > 0 && e.EndLine > 0 {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeLines, Object: e.EndLine - e.StartLine + 1})
	}
	if e.DocComment != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeDocComment, Object: e.DocComment})
	}
	if e.Signature != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeSignature, Object: e.Signature})
	}
	// xsd:string: a literal shaped like an entity ID is text, never an edge.
	for _, v := range e.Literals {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: LiteralPredicate(v), Object: v, Datatype: "xsd:string"})
	}
	return triples
}

// capabilityTriples returns triples for agentic capability metadata.
func (e *CodeEntity) capabilityTriples() []message.Triple {
	if e.Capability == nil {
		return nil
	}
	var triples []message.Triple
	if e.Capability.Name != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCapabilityName, Object: e.Capability.Name})
	}
	if e.Capability.Description != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCapabilityDescription, Object: e.Capability.Description})
	}
	for _, tool := range e.Capability.Tools {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCapabilityTools, Object: tool})
	}
	for _, input := range e.Capability.Inputs {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCapabilityInputs, Object: input})
	}
	for _, output := range e.Capability.Outputs {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCapabilityOutputs, Object: output})
	}
	return triples
}

// relationshipTriples returns triples for structural and semantic relationships.
func (e *CodeEntity) relationshipTriples() []message.Triple {
	var triples []message.Triple
	if e.ContainedBy != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeBelongsTo, Object: e.ContainedBy})
	}
	for _, id := range e.Contains {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeContains, Object: id})
	}
	for _, path := range e.Imports {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeImports, Object: path})
	}
	for _, id := range e.Implements {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeImplements, Object: id})
	}
	for _, id := range e.Extends {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeExtends, Object: id})
	}
	for _, id := range e.Embeds {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeEmbeds, Object: id})
	}
	for _, id := range e.Calls {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeCalls, Object: id})
	}
	for _, id := range e.References {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeReferences, Object: id})
	}
	for _, id := range e.Returns {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeReturns, Object: id})
	}
	if e.Receiver != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeReceiver, Object: e.Receiver})
	}
	for _, id := range e.Parameters {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeParameter, Object: id})
	}
	for _, id := range e.Uses {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeUses, Object: id})
	}
	if e.Provider != "" {
		triples = append(triples, message.Triple{Subject: e.ID, Predicate: CodeProvider, Object: e.Provider})
	}
	return triples
}

// EntityState converts the CodeEntity to a graph.EntityState for storage.
func (e *CodeEntity) EntityState() *EntityState {
	return &EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: e.IndexingProfile(),
	}
}

// EntityState mirrors graph.EntityState for local use without importing the full graph package.
// This allows the AST package to prepare data for graph storage.
type EntityState struct {
	ID              string
	Triples         []message.Triple
	UpdatedAt       time.Time
	IndexingProfile string
}

// ParseResult holds the results of parsing a Go file
type ParseResult struct {
	// FileEntity is the entity representing the file itself
	FileEntity *CodeEntity

	// Entities are all entities extracted from the file
	Entities []*CodeEntity

	// Imports are the import paths found in the file
	Imports []string

	// Package is the package name
	Package string

	// Path is the file path
	Path string

	// Hash is the content hash
	Hash string

	// GoDecls is set by the Go parser on a parse a walk started: the file's
	// declarations and module directory, which the owning pass's peer view is
	// built from (go-cross-repository-call-edges R1-A). Opaque outside
	// source/ast/golang; nothing keeps it past the pass.
	GoDecls any `json:"-"`

	// JavaDecls is the Java parser's counterpart of GoDecls: the file's types
	// with the call candidates its parse collected, which the owning pass's
	// peer view is built from (java-cross-repository-calls D1). Opaque outside
	// source/ast/java; nothing keeps it past the pass.
	JavaDecls any `json:"-"`
}

// AllTriples returns all triples from all entities in the parse result
func (r *ParseResult) AllTriples() []message.Triple {
	var triples []message.Triple
	for _, entity := range r.Entities {
		triples = append(triples, entity.Triples()...)
	}
	return triples
}

// AllEntityStates returns all entity states from the parse result
func (r *ParseResult) AllEntityStates() []*EntityState {
	states := make([]*EntityState, 0, len(r.Entities))
	for _, entity := range r.Entities {
		states = append(states, entity.EntityState())
	}
	return states
}

// RefList names one of a CodeEntity's type-reference edge lists.
type RefList int

// The type-reference edge lists a parser may upgrade.
const (
	RefReferences RefList = iota
	RefEmbeds
	RefParameters
	RefReturns
)

// RefFallbacks holds, index-aligned with References, Embeds, Parameters and
// Returns, the value each entry carried before an in-repo upgrade; "" marks
// an entry that was not upgraded.
type RefFallbacks struct {
	References []string
	Embeds     []string
	Parameters []string
	Returns    []string
}

func (e *CodeEntity) refList(l RefList) *[]string {
	switch l {
	case RefEmbeds:
		return &e.Embeds
	case RefParameters:
		return &e.Parameters
	case RefReturns:
		return &e.Returns
	default:
		return &e.References
	}
}

func (f *RefFallbacks) list(l RefList) *[]string {
	switch l {
	case RefEmbeds:
		return &f.Embeds
	case RefParameters:
		return &f.Parameters
	case RefReturns:
		return &f.Returns
	default:
		return &f.References
	}
}

// AppendRef appends target to list l. A non-empty fallback is the value the
// entry carried before an in-repo upgrade; it is kept at the same index.
func (e *CodeEntity) AppendRef(l RefList, target, fallback string) {
	refs := e.refList(l)
	if fallback != "" && e.RefFallbacks == nil {
		e.RefFallbacks = &RefFallbacks{}
	}
	if e.RefFallbacks != nil {
		fb := e.RefFallbacks.list(l)
		for len(*fb) < len(*refs) {
			*fb = append(*fb, "")
		}
		*fb = append(*fb, fallback)
	}
	*refs = append(*refs, target)
}

// The values of CodeProvider.
const (
	ProviderChecked = "checked"
	ProviderHand    = "hand"
)

// FilterRef keeps the entries of list l for which keep returns true, keeping
// their fallbacks index-aligned.
func (e *CodeEntity) FilterRef(l RefList, keep func(target string) bool) {
	refs := e.refList(l)
	var fb *[]string
	if e.RefFallbacks != nil {
		fb = e.RefFallbacks.list(l)
	}
	out := (*refs)[:0]
	var outFB []string
	for i, t := range *refs {
		if !keep(t) {
			continue
		}
		out = append(out, t)
		if fb != nil {
			v := ""
			if i < len(*fb) {
				v = (*fb)[i]
			}
			outFB = append(outFB, v)
		}
	}
	*refs = out
	if fb != nil {
		*fb = outFB
	}
}

// RestoreWithheld puts back the pre-upgrade value of every upgraded entry
// whose target is withheld, so an unpublished definition leaves the
// reference exactly as it was before the upgrade. Other entries are kept.
func (e *CodeEntity) RestoreWithheld(withheld map[string]bool) {
	if e.RefFallbacks == nil {
		return
	}
	for _, l := range []RefList{RefReferences, RefEmbeds, RefParameters, RefReturns} {
		refs, fb := *e.refList(l), *e.RefFallbacks.list(l)
		for i := range refs {
			if i < len(fb) && fb[i] != "" && withheld[refs[i]] {
				refs[i] = fb[i]
			}
		}
	}
}
