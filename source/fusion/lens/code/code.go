// Package code is the fusion code lens: it walks call and containment edges and
// hydrates verbatim source, turning the generic pkg/fusion engine into
// code_context. Since ADR-062 increment 4 the lens is stateless — bodies are
// offloaded to a storage.Store at ingest and Hydrate returns the entity's
// StorageReference HANDLE (read from triples), never a worktree read. The engine
// dereferences the handle, so a remote caller of a standalone service (ADR-0006)
// gets bodies without access to the ingesting host's disk.
package code

import (
	"context"
	"slices"
	"strings"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Lens implements fusion.Lens for code. It is stateless: every domain fact —
// including where the verbatim body lives — comes off the entity's triples.
type Lens struct{}

// New creates a code lens.
func New() *Lens { return &Lens{} }

// Name identifies the lens.
func (*Lens) Name() string { return "code" }

// ResolveMode routes anything with whitespace to nl (semantic), a file path
// with a directory to prefix, and a single identifier or bare file name to
// symbol. The nl check is first so a question that merely ends in a
// code-extension word (e.g. "where is foo.go") is not misrouted to a path lookup.
//
// A bare file name is a symbol because a file entity's display name is its base
// name, so the exact name lookup finds every file called that (#276). Prefix
// mode takes only an entity-ID prefix on the wire, so processor/code-context
// answers a path routed there itself, from the file's base name and its
// code.artifact.path triple; IsPath is the shared test for which queries those are.
func (*Lens) ResolveMode(query string) fusion.ResolveMode {
	q := strings.TrimSpace(query)
	if strings.ContainsAny(q, " \t\n") {
		return fusion.ResolveModeNL
	}
	if IsPath(q) {
		return fusion.ResolveModePrefix
	}
	return fusion.ResolveModeSymbol
}

// Domains are the entity-ID domain segments the code lens covers: the
// languages the AST parsers stamp on code entity IDs. KEEP IN SYNC with the
// registered AST parsers (source/ast/*/): a language present there but missing
// here is excluded from code_context NL retrieval scope and its handles are not
// followed. The ID domain is NOT the parser registration name (Go registers as
// "go" but stamps "golang"), so this list is maintained by hand.
var Domains = []string{"golang", "python", "typescript", "javascript", "java", "svelte", "c", "cpp", "rust"}

// IsHandle reports whether query is a full entity ID in one of Domains: a node
// handle, which processor/code-context resolves as exactly that entity. The
// domain test keeps a six-part dotted Java or Python qualified name, whose
// fourth segment is a package, a symbol query.
func IsHandle(query string) bool {
	id, err := message.ParseEntityID(strings.TrimSpace(query))
	return err == nil && slices.Contains(Domains, id.Domain)
}

// IsPath reports whether a whitespace-free query is a file path with a
// directory part, which ResolveMode sends to prefix mode.
func IsPath(query string) bool {
	return strings.ContainsAny(strings.TrimSpace(query), "/\\")
}

// Edges are the code relationships to expand: calls, containment, and the type
// dependency edges (extends/implements/references/embeds), and the Go signature and
// receiver edges (parameter/returns/receiver). The impact facet BFSes
// the incoming (reverse) direction of every impact-participating predicate, so the
// dependency edges let code_impact and the relations facet surface a type's
// dependents — subclasses (extended_by), implementers (implemented_by), referrers
// (referenced_by), embedders (embedded_by), Go functions taking or returning it
// (parameter_of, returned_by) and its Go methods (receiver_of) — instead of only
// its structural container chain.
//
// Containment is scoped to relations + paths only (Facets), NOT impact: a file/
// folder/repo that *contains* an entity is structural ancestry, not a dependent,
// so counting it in the reverse-dependency closure inflated code_impact (the
// httpx BaseClient impact=5 = 2 real subclasses + 3 containers). Per-facet edge
// selection (semstreams gh#475, beta.140) lets containment still populate the
// container/contains relations while staying out of the impact walk, making
// code_impact a clean dependency closure. A nil Facets means "all facets" — the
// dependency edges keep participating in impact, relations, and paths.
//
// Dependency edges only resolve where the parser builds matching target ids. That
// holds for Python (task #43/#44) and now Java, TypeScript/JavaScript, and Go
// (task #46 — reference-id parity + per-language cross-file resolution). A
// still-unresolved target (a star-import, a bare `node_modules` type, an
// unknown-kind cross-file reference) stays inert — the engine drops it, so no
// wrong output, just no dependent.
func (*Lens) Edges() []fusion.EdgeSpec {
	return []fusion.EdgeSpec{
		{Predicate: ast.CodeCalls, OutgoingRole: "callee", IncomingRole: "caller"},
		{
			Predicate: ast.CodeContains, OutgoingRole: "contains", IncomingRole: "container",
			Facets: []fusion.Facet{fusion.FacetRelations, fusion.FacetPaths},
		},
		{Predicate: ast.CodeExtends, OutgoingRole: "extends", IncomingRole: "extended_by"},
		{Predicate: ast.CodeImplements, OutgoingRole: "implements", IncomingRole: "implemented_by"},
		{Predicate: ast.CodeReferences, OutgoingRole: "references", IncomingRole: "referenced_by"},
		{Predicate: ast.CodeEmbeds, OutgoingRole: "embeds", IncomingRole: "embedded_by"},
		// Signature and receiver types (type-param-binding D3, #718; specs from
		// #655): a function that takes or returns the seed, and a method of the
		// seed, depend on it. Declared for every facet, but walked and projected
		// only from Go sources: code-context's goSignatureClient and filterGraph
		// drop these edges from any other language, whose parsers can still bind
		// a signature type to the wrong declaration (#717).
		{Predicate: ast.CodeParameter, OutgoingRole: "parameter", IncomingRole: "parameter_of"},
		{Predicate: ast.CodeReturns, OutgoingRole: "returns", IncomingRole: "returned_by"},
		{Predicate: ast.CodeReceiver, OutgoingRole: "receiver", IncomingRole: "receiver_of"},
		// A use the Go type checker resolved that is not a call, reference or
		// embedding (go-type-checked-uses-trial D2).
		{Predicate: ast.CodeUses, OutgoingRole: "uses", IncomingRole: "used_by"},
		// A passage that names this symbol, file or folder (doc-code-links D6).
		// Relations only: a passage is not a dependent, so code_impact neither
		// walks nor counts it.
		{
			Predicate: source.DocLinkMentions, IncomingRole: "mentioned_in",
			Facets: []fusion.Facet{fusion.FacetRelations},
		},
	}
}

// Label is the symbol name.
func (*Lens) Label(e *fusion.Entity) string { return e.First(ast.DcTitle) }

// Kind is the code entity type (function, method, struct, …).
func (*Lens) Kind(e *fusion.Entity) string { return e.First(ast.CodeType) }

// Location is the file path and line range (citation/display only — the body
// rides the handle, pre-sliced, so the engine does no line math).
func (*Lens) Location(e *fusion.Entity) fusion.Locator {
	return fusion.Locator{
		Path:  e.First(ast.CodePath),
		Lines: [2]int{e.FirstInt(ast.CodeStartLine), e.FirstInt(ast.CodeEndLine)},
	}
}

// Hydrate returns the handle to the entity's verbatim body, read from the body
// triples the producer stamped at ingest (CodeBodyStore + CodeBodyKey). It is
// (nil, nil) when no body was offloaded — a body is a best-effort facet, and the
// engine degrades the node rather than failing.
func (*Lens) Hydrate(_ context.Context, e *fusion.Entity) (*message.StorageReference, error) {
	instance := e.First(ast.CodeBodyStore)
	key := e.First(ast.CodeBodyKey)
	if instance == "" || key == "" {
		return nil, nil
	}
	return &message.StorageReference{
		StorageInstance: instance,
		Key:             key,
		ContentType:     "text/plain; charset=utf-8",
	}, nil
}
