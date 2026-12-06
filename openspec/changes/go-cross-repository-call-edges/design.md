# Design

## Context

- Binding scope: the owner's ruling of 2026-12-06 on PR #587
  (https://github.com/C360Studio/semsource/pull/587#issuecomment-7457712927) — "#576 cross-repo linking": link
  callers in another indexed repository, not only disclose them; #581's acceptance stands. This revision applies the
  judge's replacements at `sha256:86fc4f03c651` (comment 7461335822) and `sha256:41c35f665690` (comment
  7461435279), in their wording where given.
- Each `repo` source spawns its own `ast-source` (`internal/sourcespawn/sourcespawn.go:426`); a path's parser gets
  the effective authority from `deps.Platform`, the version-scoped system and the root
  (`processor/ast-source/component.go:276,350,381`); definition IDs end in `entityid.Authority.Build`
  (`source/ast/entities.go:111-133`). `Start` returns before the seed; a path's first fold comes later, in
  `seedPath` (`component.go:436-454,532-545`). A frozen checkout can change or vanish after its single pass
  (`sourcespawn/components.go:105-117`).
- Go calls: `callNameToEntityID` (`source/ast/golang/parser.go:571`) resolves `pkg.Func` only inside the caller's
  module (`inRepoImportDir`, `gomod.go:97`; first-declaration `packageFuncs`, `imports.go:267-283`), else
  `external:<path>.<name>` (`parser.go:597`). `resolveMethodCall` (`methods.go:291-369`) types a parameter or, since
  #577, a local (`locals.go:96,162,203`) and walks fields; every hop's package comes from `methodImportDir`
  (`gomod.go:113`), own module only, so `c.client.SubscribeForRequests` (`processor/code-context/component.go:90`)
  emits nothing.
- Fingerprints include call targets; a full pass republishes any file whose targets changed (`resolution.go:81-120`).
  `code_impact` knows each dependent's incoming role (`caller` for `calls`, `source/fusion/lens/code/code.go:100`)
  and reports the caller's declaration start as `line` (`parser.go:318-319`, `dependents.go:247-254,283-301`).

## Decisions

### D1 The caller emits its own edge to the admitted ID (recommended)

The caller emits its own calls edge to the exact ID admitted by the defining source, including its defining file
and receiver scope. Resolve a package served by the caller's own module with the existing local rules. A directory
inferred solely from the caller's module prefix does not establish that the package is local. When the caller has
no package there and a unique peer serves the import from its separately indexed root module, use that peer's
admitted package for function, field, result and method lookup. If the local package exists but its symbol is
missing or ineligible, preserve the local result. The existing package scan (`imports.go:101-111`) decides "no
package there", since `inRepoImportDir` accepts `example.org/sdk/v2` in module `example.org/sdk` on the prefix alone
(`gomod.go:97-123`). The ID is copied from the D2 view: no second ID builder, alias, peer write or edge writer. A package-qualified call first binds its qualifier through exactly
one of the file's imports, counting aliases and the snapshot's agreed package name for unaliased imports, as
`uniqueBinding` does (`locals.go:136`), then needs exactly one eligible declaration of that name, or it stays
`external:` (two files or a constrained file give no entry). Local resolution, including the first-declaration
`packageFuncs` table, is unchanged. Rejected: query-time matching (a method call on another
module's type leaves no marker), and a post-ingest linker (a second writer of edges for entities it does not own).

### D2 Peers publish a read-only snapshot of admitted declarations (recommended)

Each Go path exposes a read-only view of the declarations its index admitted, including their existing IDs and the
type information needed for field and result lookup. Readers in the same effective authority take a synchronized
snapshot. A path becomes usable after its first successful index and fold, refreshes its module identity and
declarations with indexing, and withdraws its own registration on stop.

- **Content.** The root `go.mod` module path and, per admitted package of that root module (no nested `go.mod` in
  between): its agreed package name; each function with exactly one eligible declaration, with its admitted ID
  and declared result types; each unambiguous type's directly declared fields and the admitted ID of each method
  declared directly on it.
- **Build.** Build the candidate from the folded pass. Install it only once the pass completes and all required
  declaration publications have been accepted by the existing publisher. On cancellation or refusal, keep the
  previous successful view, or leave the path unavailable before its first success. Seed and sweep log per-file
  publication errors and can still return success (`component.go:570-582,830-863`), so the existing publication
  outcome decides, with no graph read-back. IDs come only from that pass's admitted entities. Field and result types are bound with the owner's own
  `uniqueBinding`/`methodImportDir` into (import path, type name), so each type carries its declaring repository;
  a type outside the owner's module is left out. The view is immutable; a per-file watch event does not refresh it
  (`// shortcut: watch-only edits reach peers at the next sweep; upgrade if sweeps are disabled in practice`).
- **Registry.** One process-wide table in `processor/ast-source` under a `sync.RWMutex`: effective authority →
  registrations identified by their path watcher (`component.go:327-395`), each holding one view pointer that a
  refresh swaps. `Stop` removes the registrations of its component's own path watchers; a replacement has distinct
  watchers, so a late `Stop` cannot remove them. No component token is minted. The consumer's `parseMu` plays no
  part in protecting the table.
- **Match.** A consumer pass reads the registry once. Within the effective authority, exclude only the calling
  path's registration. Every other path participates in the unique-owner check, including a sibling in the same
  component (one AST source can own both roots). An import path matches a view whose module path equals it or is
  a slash-delimited prefix of it (`example.org/eng` does not serve `example.org/engine`), and needs exactly one
  eligible owner; two claimants give none. A package the caller's module has resolves locally (D1). Lookups never
  read the peer's disk, live parser or admission callbacks, so a frozen peer stays linked by what it admitted.

Rejected: per-consumer peer parsers over the peer's disk (they link symbols the peer never indexed and lose ones
it still serves once a frozen checkout changes, and copy a parser per consumer-peer pair); a boot-time peer list
(misses sources added while running).

### D3 Scope: Go calls, with the declaring repository threaded through local typing (recommended)

Peer lookup runs only from the call paths: `callNameToEntityID`, `resolveMethodCall`'s parameter and field hops
and final method lookup, and #577's local typing (`initializerFunc`, `resultType`, `uniqueTypeDir`;
`methods.go:326-363`). A type location becomes either a directory in the caller's module or a (peer view, import
path) pair, so a peer constructor returning unqualified `*Client` yields the peer's `natsclient.Client` from its
snapshot entry, and a consumer type also named `Client` cannot capture it. References, implements, embeds and
extends share `typeDir`/`resolveQualifier` and keep in-repo-only behaviour; they and other languages are a
follow-up issue.

### D4 Version semantics, label and freshness (recommended)

Links are by import path and symbol name against the peer's last admitted index; the caller's `go.mod`
require/replace is not read. A symbol the view holds no entry for (absent, unpublished, folded, competing,
constrained or not unique) gets no edge. Mark a cross-system Go caller of this kind with `linked_by:
import_path_and_symbol`: page construction already knows the incoming role, so the label goes on a `caller` whose
system differs from the seed's, and never on a cross-system implementer or reference. `complete` stays about the
graph read. A tracked caller reconciles added, moved and removed targets on its first successful full pass that
observes the peer's updated index. A caller without a periodic pass has no interval guarantee; a one-shot caller
retains its seed result. Sixty seconds is the spawned watched-source default (`sourcespawn/components.go:114-117`).

## Acceptance

The two-repository test (semengine and semsource checkouts) runs `code_impact {"query": "SubscribeForRequests"}`
and asserts, on semengine's `(*natsclient.Client).SubscribeForRequests`, the incoming semsource `caller`
`(*Component).subscribeVerb`, identified by repository `github-com-c360studio-semsource` and path
`processor/code-context/component.go`, with `linked_by`. At `036823a` it verifies the reported declaration start,
281, and the call at 283 within that declaration. The page adds no call-site lines.

## Risks / Trade-offs

- Staleness: until the caller's reconciling pass, an edge can point at a removed symbol (still queryable under
  retention) or miss an added one. A pinned older API links to today's same-named symbol; `linked_by` is the signal.
- Two package-location kinds on #577's merged path; confusing them is the main implementation risk (tests 1.3, 1.3a).

## Migration Plan

New edges only; no identity change and no reseed. Rollback is a revert (the next full pass drops the edges).

## Open Questions

- D1-D4 above, each with its recommended option. Approving accepts all four.
