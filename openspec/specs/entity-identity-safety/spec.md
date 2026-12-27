# entity-identity-safety Specification

## Purpose
Every entity ID SemSource produces is deterministic AND valid per the graph-ingest
per-segment contract, for all languages and path/symbol shapes — sanitization is
centralized in `entityid` (SanitizeSegment: byte-stable for valid fragments,
hash-disambiguated for invalid ones) so nodes and edge endpoints always agree and
no produced entity can be silently rejected downstream (audit 2026-07-19).
## Requirements
### Requirement: Produced entity IDs satisfy the graph-ingest segment contract

Every entity ID produced by any SemSource source handler SHALL be a 6-part ID whose every segment
matches the graph-ingest per-segment contract (first byte alphanumeric; remaining bytes
`[a-zA-Z0-9_-]`), for all supported languages and all path/symbol shapes, while remaining
deterministic (same input → same ID) and collision-resistant (distinct inputs that sanitize
identically are disambiguated by a content-hash fallback).

#### Scenario: SvelteKit route component

- **WHEN** the AST source indexes `src/routes/+page.svelte`
- **THEN** the component and file entity IDs contain no `+` in any segment, pass semstreams
  `ValidateEntityID`, and are identical across repeated indexing runs

#### Scenario: Bracketed and grouped route directories

- **WHEN** a symbol is defined under `src/routes/[slug]/` or `src/routes/(group)/` or `@modal/`
- **THEN** its entity ID segments contain none of `[ ] ( ) @` and pass semstreams `ValidateEntityID`

#### Scenario: Dollar identifiers and leading underscores

- **WHEN** a TypeScript `const clicks$` or a symbol under `_examples/` is indexed
- **THEN** the produced segments start with an alphanumeric byte, contain no `$`, and pass
  semstreams `ValidateEntityID`

#### Scenario: Distinct inputs stay distinct

- **WHEN** two distinct raw symbols or paths sanitize to the same base segment
- **THEN** their final IDs differ (hash-fallback disambiguation)

### Requirement: Edge endpoints byte-match node identity

Relationship edges (contains, calls, references, and all other emitted edges) SHALL construct
their endpoint IDs through the same sanitization as node IDs, so that every edge endpoint that
refers to an indexed entity byte-matches that entity's ID.

#### Scenario: Contains edge for a sanitized component

- **WHEN** a file entity contains a symbol whose ID required sanitization
- **THEN** the `code.structure.contains` edge target equals the symbol's node ID byte-for-byte

### Requirement: Object-derived entity identity comes from the object key, never from a local path

An entity produced from an object store SHALL derive its identity from the object's key within the
bucket, and MUST NOT incorporate any local filesystem path used to fetch, cache, or materialize that
object. The bucket identifier SHALL supply the system segment, subject to the same normalization
every other system slug receives, and the existing explicit-project override SHALL take precedence
when configured.

This is the first identity source in SemSource where a purely local, non-intrinsic value —
a cache or temp path — is available at construction time and would produce a stable-looking ID that
silently changes between hosts, runs, or cache eviction. The requirement is therefore stated
directly rather than left implied by the general determinism contract.

#### Scenario: The same object fetched through different local locations

- **WHEN** the same bucket object is ingested on two hosts whose local cache or temp directories
  differ
- **THEN** both produce byte-identical entity IDs

#### Scenario: Re-ingest after a restart

- **WHEN** a service restarts and re-seeds a previously ingested prefix
- **THEN** every object produces the entity ID it produced before the restart
- **AND** the seed is re-derivable from the bucket alone

#### Scenario: Object keys that are not legal ID segments

- **WHEN** an object key contains `/`, spaces, or bytes outside the ID alphabet
- **THEN** the produced segments satisfy the graph-ingest per-segment contract
- **AND** they pass semstreams `ValidateEntityID`

#### Scenario: Keys that differ only past the truncation boundary

- **WHEN** two objects have keys sharing a long common prefix and differing only beyond the point
  where segment truncation applies
- **THEN** their entity IDs differ

#### Scenario: Content changes do not change identity

- **WHEN** an object at a given key is replaced with different content
- **THEN** its entity ID is unchanged
- **AND** the new content hash travels as a triple rather than as part of the ID

### Requirement: One entity ID per declaration within a parse pass
Every registered parser SHALL give distinct declarations distinct entity IDs or fold same-symbol declarations into one entity, and the AST source MUST NOT publish two declarations under one ID from any parser. Every discriminator SHALL apply to every declaration of its kind, never only to colliding ones.

#### Scenario: Java overloads get distinct, stable IDs
- **WHEN** a Java class declares `visit(Text)` and `visit(Count)`
- **THEN** the parse result carries two method entities with distinct IDs
- **AND** each ID is unchanged when a third `visit` overload is added or a sibling's parameter is renamed

#### Scenario: Block-scoped TypeScript locals are not entities
- **WHEN** a test file declares `const fetcher` inside five separate test callbacks
- **THEN** the parse result carries no entity for any of those `fetcher` declarations
- **AND** the file's module-level declarations keep their current IDs

#### Scenario: A Java constructor and a same-named method differ
- **WHEN** a Java class `Foo` declares the constructor `Foo(int)` and the method `void Foo(int)`
- **THEN** the parse result carries two entities with distinct IDs

#### Scenario: Java array dimensions are part of the signature
- **WHEN** a Java class declares `m(int)` and `m(int[])`
- **THEN** the parse result carries two entities with distinct IDs

#### Scenario: Local TypeScript functions are not entities
- **WHEN** two test callbacks in one file each declare `function inner() {}` and `const helper = () => {}`
- **THEN** the parse result carries no entity for any of those declarations

#### Scenario: TypeScript accessor pairs get distinct IDs
- **WHEN** a class declares `get size()` and `set size(v)`
- **THEN** the parse result carries two entities with distinct IDs

#### Scenario: Go blank declarations are not entities
- **WHEN** a Go file declares `var _ io.Reader = (*T)(nil)`, `var _ io.Writer = (*T)(nil)` and a `const ( _ = iota; A; B )` block
- **THEN** the parse result carries no entity for any blank declaration
- **AND** carries entities for `A` and `B`

#### Scenario: A C or C++ prototype and its definition fold onto the definition
- **WHEN** a C or C++ file declares `static int f(int x);` and later defines `static int f(int x) { return g(x); }`
- **THEN** the parse result carries one entity for `f`
- **AND** that entity carries the definition's lines
- **AND** in C, which extracts calls, it carries the definition's call to `g`

#### Scenario: Alternative preprocessor branches fold onto the first
- **WHEN** a C or C++ file defines `move_cursor` under `#ifdef _WIN32` and again under `#else`
- **THEN** the parse result carries one entity for `move_cursor`, with the first branch's lines

#### Scenario: Python property accessors get distinct IDs
- **WHEN** a Python class declares `@property def x`, `@x.setter def x` and `@x.deleter def x`
- **THEN** the parse result carries three entities with the instances `x`, `x-setter` and `x-deleter`, all named `x`

#### Scenario: Python overload stubs give way to the implementation
- **WHEN** a Python module declares two `@overload def f` stubs and then `def f`
- **THEN** the parse result carries one entity for `f`, with the implementation's lines

#### Scenario: A redefined Python name keeps its last binding
- **WHEN** a Python class defines `predict` twice
- **THEN** the parse result carries one entity for `predict`, with the second definition's lines
- **AND** a class bound twice carries only the later body's methods

#### Scenario: A duplicate ID that reaches the AST source is kept once and surfaced
- **WHEN** a parse result from any parser still carries two entities with one ID
- **THEN** the AST source publishes only the first in parse order, before any body is offloaded
- **AND** the source status `id_collisions` count increases by one, and one aggregated warning names the file

#### Scenario: Methods of generic Go types are named by their type
- **WHEN** a Go file declares `func (a *A[T]) Get() T`, `func (b B[T]) Get() T` and `func (c *C[K, V]) Get(k K) V`
- **THEN** the parse result carries three method entities whose instances end in `-A-Get`, `-B-Get` and `-C-Get`
- **AND** each carries a `code.relationship.receiver` edge to its own type
- **AND** renaming a type parameter changes none of the IDs

### Requirement: Sources that would share an entity-ID system are refused
SemSource SHALL refuse a source set in which two ast-source roots, two document roots (doc-source paths and objectstore-source buckets, which mint one `web` document ID space), or two media roots of one kind (image-, audio- or video-source paths; each kind mints its own entity types, so roots of different media kinds never collide), or two git-source repositories (each rooted at its `repo_path`, else its `repo_url`, under the branch-scoped repo slug its handler mints), or two config-file roots (cfgfile-source paths, whose IDs are keyed by the manifest path relative to the root), would mint entity IDs under the same org and system, unless the collision includes a submodule pin and every root in it has the same parse scope (languages, excludes and vendored-JS indexing), and every non-pin root in it declares the pin's project and version and is the top level of a checkout whose HEAD is the pinned SHA. Two sources that build one component instance from different roots SHALL be refused whatever their systems, and a runtime add SHALL NOT re-enable a name that boot discovery owns from a different root. The refusal MUST happen before any colliding component publishes or any colliding configuration is written: at `semsource validate` and `semsource run` over the file's sources, at boot over the retained and discovered sets before discovery writes them, at a runtime `add_source` request, and at ast-source and doc-source component validation. The error SHALL name each colliding source and the shared system. Entity identity SHALL NOT change: the root is not added to the ID.

#### Scenario: Two ast sources under one project are refused
- **GIVEN** a config with ast sources at `./a` and `./b`, both with `project: svc` and no version
- **WHEN** `semsource validate` runs
- **THEN** it fails with an error naming both sources and system `svc`
- **AND** `semsource run` refuses to start with the same error

#### Scenario: Different versions of one project are admitted
- **GIVEN** ast sources at `./v1` and `./v2`, both with `project: lib`, with versions `1.0` and `2.0`
- **WHEN** the config is validated
- **THEN** no collision is reported

#### Scenario: A doc source with several roots under one project is refused
- **GIVEN** a docs source with paths `./a` and `./b` and `project: handbook`
- **WHEN** the config is validated
- **THEN** it fails with an error naming both roots and system `handbook`

#### Scenario: A runtime add that collides is refused and not persisted
- **GIVEN** a running deployment with an ast source under project `svc`
- **WHEN** an `add_source` request adds another ast source at a different path with `project: svc`
- **THEN** the reply carries error code `validation_failed` naming the existing instance
- **AND** the desired manifest is unchanged

#### Scenario: Submodule pins of one SHA are admitted
- **GIVEN** two parent repos that each link the same submodule at the same gitlink SHA
- **WHEN** boot discovery expands both into submodule pins
- **THEN** no collision is reported and both pins start

#### Scenario: A standalone source at a pin's identity shares the pin's IDs
- **GIVEN** a parent repo whose submodule is pinned at gitlink SHA `b1256521ee39`
- **AND** a standalone ast source for the same code with the pin's project and `version: b1256521ee39`
- **AND** the standalone's checkout HEAD is `b1256521ee39` and it indexes the pin's languages
- **WHEN** boot plans both
- **THEN** no collision is reported and both write the same entity IDs

#### Scenario: A standalone at a pin's identity that differs from the pin is refused
- **GIVEN** a submodule pin at gitlink SHA `b1256521ee39` indexing `go`
- **AND** a standalone ast source with the pin's project and `version: b1256521ee39` whose checkout HEAD is another commit, or which indexes other languages
- **WHEN** boot plans both
- **THEN** it fails with an error naming both sources and what differs

#### Scenario: A docs source and an object-store source under one project are refused
- **GIVEN** a docs source with `project: handbook` and an object-store source with `project: handbook`
- **WHEN** the config is validated
- **THEN** it fails with an error naming both sources and system `handbook`

#### Scenario: A discovered branch that collides with a retained runtime source is refused before it is written
- **GIVEN** a retained runtime-added ast source at `/retained/standalone` with `project: svc-feature`
- **AND** boot discovery finds a worktree at `/discovered/worktree` with `project: svc` on branch `feature`, building the same instance
- **WHEN** boot admits discovered sources
- **THEN** boot refuses, naming both roots
- **AND** no discovered configuration is written and the retained source is unchanged

#### Scenario: Two operator sources at one project and version still collide
- **GIVEN** ast sources at `./a` and `./b`, both with `project: lib` and `version: 1.0`, and no submodule pin
- **WHEN** the config is validated
- **THEN** it fails with an error naming both sources

#### Scenario: Same-SHA pins that index different languages are refused
- **GIVEN** two parent repos that link the same submodule at one gitlink SHA, one indexing `go` and the other `python`
- **WHEN** boot discovery expands both into submodule pins
- **THEN** boot refuses, naming both pins and their languages, before any discovered configuration is written

#### Scenario: A subdirectory of a checkout at the pinned SHA is not the pin's checkout
- **GIVEN** a submodule pin at gitlink SHA `b1256521ee39`
- **AND** a standalone ast source with the pin's project and version rooted at a subdirectory of a checkout whose HEAD is `b1256521ee39`
- **WHEN** boot plans both
- **THEN** it fails with an error naming both sources and saying the root is not a checkout's top level

#### Scenario: A runtime add cannot take over a discovered name from another root
- **GIVEN** boot discovery owns `ast-source-svc-feature` from `/discovered/worktree`, and an operator has removed it
- **WHEN** an `add_source` request would build `ast-source-svc-feature` from `/retained/standalone`
- **THEN** the reply carries error code `validation_failed` naming the discovered root
- **AND** the desired manifest is unchanged

#### Scenario: Two object-store sources that build one instance from different roots are refused
- **GIVEN** an object-store source for bucket `b-x` and another for bucket `b` with prefix `x`
- **WHEN** the config is validated
- **THEN** it fails with an error naming both roots and instance `objectstore-source-b-x`

#### Scenario: Two discovered pins that build one instance from different parents are refused before they merge
- **GIVEN** two local git parents at different paths with one project, each linking the same submodule at one gitlink SHA, one indexing `go` and the other `python`
- **WHEN** boot discovery plans both pins
- **THEN** boot refuses, naming both pin roots, before any discovered configuration is written

#### Scenario: A pin member with a different parse scope is refused
- **GIVEN** a submodule pin and a standalone source at its identity, at the pinned HEAD with the pin's languages
- **AND** the standalone sets `index_vendored_js: true` while the pin does not
- **WHEN** boot plans both
- **THEN** it fails with an error naming both sources and the differing option

#### Scenario: Two image sources that reach one root are refused
- **GIVEN** an image source with paths `/m/x` and `/m/b`, and another image source with path `/m/b`
- **WHEN** the config is validated
- **THEN** it fails with an error naming both sources and system `b`
- **AND** the error tells the operator to give each media source distinct, non-overlapping paths whose directory names differ, not a project or version

#### Scenario: An image and an audio source over one root are admitted
- **GIVEN** an image source and an audio source, both with path `/m/b`
- **WHEN** the config is validated
- **THEN** no collision is reported

#### Scenario: Two git repositories with one directory name are refused
- **GIVEN** git sources at `/a/core` and `/b/core`, with no URL and no branch slug
- **WHEN** `semsource validate` runs
- **THEN** it fails with an error naming both sources and system `core`
- **AND** the error tells the operator to give each a distinct repo URL or directory name
- **AND** `semsource run` refuses to start with the same error

#### Scenario: One repository on two branch slugs is admitted
- **GIVEN** git sources at `/r/core` with branch slugs `main` and `feature`
- **WHEN** the config is validated
- **THEN** no collision is reported

### Requirement: Config-file entities are keyed by their declaring file
The config-file source SHALL include the declaring manifest's path, relative to the source root, in the instance of every entity it mints, and MUST NOT let two manifests under one source root write one entity ID. No instance SHALL depend on the checkout's location or folder name. Two roots that share a system are refused by the shared-system rule; declarations of one artifact within one manifest fold into one entity.

#### Scenario: One coordinate declared by two manifests gets two IDs
- **WHEN** `a/pom.xml` declares `org.slf4j:slf4j-api:2.0.9` with scope `test` and `b/build.gradle` declares it under `implementation`
- **THEN** the source publishes two `config.dependency` entities with distinct IDs
- **AND** one carries `dependency-scope` `test` and the other `dependency-configuration` `implementation`, and neither carries both

#### Scenario: Same-named Gradle directories do not collide
- **WHEN** a source root contains `a/core/build.gradle` and `b/core/build.gradle`
- **THEN** the source publishes two Gradle project entities with distinct IDs

#### Scenario: Two Dockerfiles sharing a base image keep their own ports
- **WHEN** two Dockerfiles both use `FROM golang:1.23` and expose different ports
- **THEN** the source publishes two `config.image` entities, each with its own file's ports and path

#### Scenario: IDs do not depend on the checkout location
- **WHEN** one tree is ingested from two different absolute checkout paths
- **THEN** every config-file entity ID is the same in both

#### Scenario: Two config roots under one project are refused
- **WHEN** one config source lists the paths `/r/a` and `/r/b` with project `shared`, each holding a root-level `package.json` with no name
- **THEN** `semsource validate` refuses the source set, naming both roots and the system `shared`

#### Scenario: A project override hides the checkout folder name
- **WHEN** a source with project `osh-core` is ingested from folders named `osh-core` and `osh-core-2`, each with a root-level `build.gradle`
- **THEN** every config-file entity ID is the same in both

### Requirement: TypeScript module-declaration members are keyed by their raw specifier
The TypeScript and Svelte parsers SHALL scope a member of a `declare module "<specifier>"` block by a segment derived from the raw specifier, and MUST NOT give it the ID of a dotted-namespace member or of a member of another specifier that differs only in `.`, `/` or `-`. Identifiers deliberately constructed to spell a segment's hash are outside this guarantee (https://github.com/C360Studio/semsource/issues/380); the runtime collision guard keeps the first such declaration.

#### Scenario: A string module and a dotted namespace declare one name
- **WHEN** one file declares `declare module "foo.bar" { export function x() {} }`, `declare module "foo/bar" { export function x() {} }` and `namespace foo.bar { export function x() {} }`
- **THEN** the parse result carries three function entities named `x` with distinct IDs
- **AND** the `namespace foo.bar` member keeps the ID it had before this change

### Requirement: Declarations of one artifact within a manifest fold into one entity
The config-file source SHALL mint one entity per artifact within a manifest, keeping each usage (scope, configuration, dev or indirect) as a fact on it, and MUST NOT emit two states under one ID or name one ID twice in a manifest's edges. A Maven type other than `jar`, a Maven classifier, and the exact image reference SHALL be part of the instance of every declaration that carries them.

#### Scenario: One Gradle coordinate under two configurations folds into one entity
- **WHEN** one `build.gradle` declares `org.slf4j:slf4j-api:2.0.9` under `implementation` and under `testImplementation`
- **THEN** the source publishes one `config.dependency` entity for it, carrying `dependency-configuration` `implementation` and `testImplementation`
- **AND** the Gradle project's `requires` edges name that entity once

#### Scenario: One Maven coordinate under two scopes folds into one entity
- **WHEN** one `pom.xml` declares `junit:junit:4.13.2` with scope `compile` and again with scope `test`
- **THEN** the source publishes one `config.dependency` entity for it, carrying `dependency-scope` `compile` and `test`

#### Scenario: A Maven test-jar is its own entity
- **WHEN** one `pom.xml` declares `org.acme:core:1.0` and `org.acme:core:1.0` with `<type>test-jar</type>`
- **THEN** the source publishes two `config.dependency` entities with distinct IDs
- **AND** the plain declaration has the ID it had before `<type>` was parsed

#### Scenario: An npm dependency in both sections is a prod dependency
- **WHEN** one `package.json` lists `lodash` `^4.17.21` in `dependencies` and in `devDependencies`
- **THEN** the source publishes one `config.dependency` entity for it with `dependency-kind` `npm-prod`

#### Scenario: Images that slugify alike stay distinct
- **WHEN** one Dockerfile has `FROM foo/bar:1` and `FROM foo-bar:1`
- **THEN** the source publishes two `config.image` entities with distinct IDs

### Requirement: Config-file dependency and image identity excludes the version
A config-file dependency's entity ID SHALL be derived from its coordinate and declaring file only, and an image's from its name without tag or digest and its declaring file. A version or tag MUST be a fact on the entity, never part of its ID. One manifest declaring one coordinate at several versions, or one image at several tags, SHALL produce one entity carrying every declared value.

#### Scenario: A version bump updates the dependency in place
- **GIVEN** `go.mod` requires `github.com/a/b v1.2.0` and has been ingested
- **WHEN** it is changed to require `github.com/a/b v1.3.0` and re-ingested
- **THEN** exactly one `config.dependency` entity exists for `github.com/a/b` in that manifest
- **AND** it carries version `v1.3.0` and not `v1.2.0`

#### Scenario: Image tags do not split an image
- **GIVEN** a Dockerfile with `FROM golang:1.22 AS build` and `FROM golang:1.23`
- **WHEN** it is ingested
- **THEN** one `config.image` entity exists for `golang` in that file, carrying both references

#### Scenario: A registry port is not a tag
- **WHEN** a Dockerfile uses `FROM registry:5000/team/app:1.0`
- **THEN** the image name used for identity is `registry:5000/team/app`

#### Scenario: A Gradle classifier is its own artifact
- **GIVEN** a `build.gradle` declaring `org.lwjgl:lwjgl:3.3.1` and `org.lwjgl:lwjgl:3.3.1:natives-linux`
- **WHEN** it is ingested
- **THEN** two `config.dependency` entities exist for `org.lwjgl:lwjgl`, each with version `3.3.1`
- **AND** only one carries classifier `natives-linux`

### Requirement: Git commit entity IDs carry the full object name
A git commit's entity ID SHALL use the commit's full object name as its instance segment, never a prefix of it. The shortened SHA MAY remain a fact on the entity.

#### Scenario: Two commits sharing a seven-character prefix stay distinct
- **GIVEN** two commits whose SHAs share their first seven characters
- **WHEN** the git source ingests both
- **THEN** two distinct `git.commit` entity IDs exist, each ending in its full SHA

### Requirement: Name-derived instance segments use a reversible encoding
An instance segment derived from a document path, object key, passage, git author, git branch, media file or keyframe SHALL use a reversible encoding: bytes in `[A-Za-z0-9-]` pass through and every other byte, `_` included, MUST be escaped; a first byte that is `0` or not alphanumeric MUST be escaped behind a `0` prefix. Distinct inputs within one system SHALL never share an instance, by construction rather than by hash; `SanitizeSegment`'s hash-suffix passthrough MUST NOT be used.

#### Scenario: Paths that differ only in punctuation are distinct documents
- **GIVEN** one doc root holding `docs/a-b.md`, `docs/a/b.md`, `docs/a.b.md` and `docs/a b.md`
- **WHEN** the doc source ingests the root
- **THEN** four distinct document entity IDs exist, and no passage ID is shared between them

#### Scenario: Object keys that differ only in punctuation are distinct documents
- **GIVEN** an object-store source listing `2024.01/r.md` and `2024-01/r.md`
- **WHEN** it ingests both
- **THEN** two distinct document entity IDs exist

#### Scenario: A literal name equal to another name's sanitized form stays distinct
- **GIVEN** a repository with branches `feature/x` and `feature-x-217d2bf5`, and commits by `a.b@x.com` and `a-b@x.com`
- **WHEN** the git source ingests them
- **THEN** two distinct `git.branch` IDs and two distinct `git.author` IDs exist

#### Scenario: A plain branch name keeps its ID
- **WHEN** the git source ingests branch `main`
- **THEN** the branch instance segment is `main`

#### Scenario: A leading zero is escaped behind a 0 prefix
- **WHEN** a document named `0-intro.md` is encoded
- **THEN** its instance segment is `0_30-intro_2emd`, not `0-intro_2emd`

### Requirement: Name-derived IDs over the size limit are hashed or refused, never truncated
When an encoded name-derived ID would exceed the entity-ID byte limit, its instance SHALL become a reserved-prefix form carrying the full SHA-256 of the raw name. That prefix MUST be one no encoded instance can start with. If that form still exceeds the limit, the producer MUST refuse the item: it publishes no entity and writes no blob for it, counts the refusal, and logs the name. Truncation that folds two names onto one ID MUST NOT occur.

#### Scenario: Two long paths sharing a prefix stay distinct
- **GIVEN** two document paths that share their first 300 bytes and whose encoded IDs exceed the limit
- **WHEN** the doc source ingests both
- **THEN** two distinct document IDs exist, each within the limit

#### Scenario: An ID at exactly the limit is kept as encoded
- **WHEN** a path's encoded ID is exactly the byte limit
- **THEN** the ID uses the encoded instance, not the hashed form

#### Scenario: An authority with no room for the hashed form is refused at config load
- **GIVEN** a configuration whose `namespace` plus `platform_id` total 77 bytes
- **WHEN** the configuration is loaded or validated
- **THEN** it is refused and no source is ingested

#### Scenario: A long document name under the widest admitted authority is hashed, not refused
- **GIVEN** a `namespace` plus `platform_id` of 76 bytes and a document whose encoded ID exceeds the limit
- **WHEN** the doc source ingests it
- **THEN** its ID uses the hashed form within the limit, and nothing is refused

#### Scenario: Under a long repository system, only the git items that cannot fit are refused
- **GIVEN** a git repository whose system makes the author and branch prefixes 248 bytes, so branch `main` (252 bytes) and author `a_40x` (253) fit but the 40-hex commit ID (288) does not
- **WHEN** the git source ingests the repository
- **THEN** the branch and author are published, the commit is not, and the one refusal is counted and logged

#### Scenario: A repository system with no room for any git instance refuses each git item
- **GIVEN** a git repository whose system alone puts the author and branch prefixes over 256 bytes
- **WHEN** the git source ingests the repository
- **THEN** no author, branch or commit entity is published, and each of the three refusals is counted and logged

### Requirement: Media entity identity is the file's path within its root
An image, video or audio entity's instance SHALL be the encoded path relative to its configured root, and a keyframe's SHALL be the encoded video path and its canonical frame time. The content hash SHALL remain a fact. Blob, thumbnail and keyframe storage keys MUST be derived from the entity's system and instance, never from a frame index, and the ID MUST be built before any blob is written. A media source whose roots of one kind share a system MUST be refused before ingest.

#### Scenario: Distinct files never share an entity or a blob key
- **GIVEN** two different image files in one root
- **WHEN** the image source ingests them with a store configured
- **THEN** they have distinct entity IDs and distinct `storage_ref` keys

#### Scenario: Two roots with one directory name are refused
- **GIVEN** an image source with paths `/a/photos` and `/b/photos`, each holding a `cover.png` with different bytes
- **WHEN** `semsource validate` runs, the source is added at runtime, or the image handler is started with both roots
- **THEN** it is refused naming both roots, and no entity or blob is written

#### Scenario: An edited file stays one entity
- **GIVEN** an ingested image at `img/a.png`
- **WHEN** its bytes change and it is re-ingested
- **THEN** exactly one image entity exists for `img/a.png`, with the same ID and the new file hash

#### Scenario: Identical files at two paths are two entities
- **WHEN** byte-identical files exist at `img/a.png` and `img/b.png` in one root
- **THEN** two image entities exist, each with its own file path and blob key

### Requirement: Keyframe identity is the frame's source presentation time
In every extraction mode, interval included, a keyframe's canonical time SHALL be the source presentation timestamp of the selected input frame, converted exactly to integer microseconds; never an output or grid time, an index times an interval, or a whole-second rounding. One source frame MUST NOT yield two keyframes. That one value MUST form the keyframe's ID, its blob key and its video's reference to it. Two selected frames of one extraction that share a canonical time MUST make that extraction failed.

#### Scenario: A scene cut that moves keeps no stale identity
- **GIVEN** a generated clip whose one scene cut is at 10s, ingested in scene mode through ffmpeg
- **WHEN** the clip is replaced by one whose cut is at 12s, with the same number of selected frames
- **THEN** the new keyframe's ID and blob key differ from the old keyframe's

#### Scenario: A move within one second is a new keyframe
- **GIVEN** a generated clip whose scene cut is at 10.2s, ingested in scene mode through ffmpeg
- **WHEN** the clip is replaced by one whose cut is at 10.6s, with the same number of selected frames
- **THEN** the new keyframe's ID and blob key differ from the old keyframe's

#### Scenario: Interval-mode frames that move within their slots are new keyframes
- **GIVEN** a generated 5 fps clip whose first frame in each 1-second slot is at 0s, 1s and 2s, ingested in interval mode through ffmpeg
- **WHEN** it is replaced by a clip with the same slot count whose first frames are at 0.2s, 1.2s and 2.2s
- **THEN** each new keyframe's ID, blob key and parent reference use 200000, 1200000 and 2200000 microseconds, and the old keyframes are marked stale

### Requirement: Two git sources of one remote repository on different branches are refused

SemSource SHALL refuse, offline over declarations, two path-less git sources that share one checkout or one git instance and declare different branches (unset differs from set), a multi-branch clone declaring none. It MUST refuse at `semsource validate`, at `semsource run` before expansion, and at `semsource add` before writing, naming both entries; runtime `add_source` SHALL replace an ordinary entry and refuse only over a discovery-owned clone. It SHALL NOT change checkouts, names or IDs.

#### Scenario: Two single-branch sources of one URL on different branches are refused
- **GIVEN** a config with `repo` sources for one URL, one with `branch: main` and one with `branch: feature/b`
- **WHEN** `semsource validate` runs
- **THEN** it fails with an error naming both entries, `main` and `feature/b`
- **AND** `semsource run` refuses to start with the same error

#### Scenario: A single-branch source beside a remote multi-branch source of its URL is refused before any remote call
- **GIVEN** a remote multi-branch source for a URL with `branches` `main` and `feature/*`, whose checkout exists from an earlier boot
- **AND** a `git` source for the same URL with `branch: feature/b`
- **WHEN** `semsource run` boots
- **THEN** it refuses with an error naming the clone and the `git` entry and their branches
- **AND** the remote received no request and the checkout and its worktrees are unchanged

#### Scenario: Two spellings of one repository on different branches are refused
- **GIVEN** a `repo` source for `https://host/acme/app` with `branch: main`
- **AND** a `git` source for `git@host:acme/app.git` with `branch: feature/b`, which builds another git instance but the same checkout
- **WHEN** the config is validated
- **THEN** it fails naming both entries, their branches and the shared checkout

#### Scenario: An explicit default branch beside a multi-branch clone is refused
- **GIVEN** a remote multi-branch source for a URL whose default branch is `main`
- **AND** a `repo` source for the same URL with `branch: main`
- **WHEN** the config is validated
- **THEN** it fails naming the clone with no declared branch and the `repo` entry with `main`

#### Scenario: Equal declared branches pass the branch guard
- **GIVEN** two `repo` sources for one URL with the same `branch`, or a remote multi-branch source and a `repo` source for its URL, both with no `branch`
- **WHEN** the config is validated
- **THEN** the branch guard reports nothing
- **AND** the other boot checks still apply: a multi-branch source listing the default branch beside an unbranched entry of its URL is refused for sharing the checkout's roots (#349)

#### Scenario: The upgrade note's layout boots over the pre-upgrade checkout
- **GIVEN** a checkout seeded before the upgrade that holds `feature/b`, from a `git` source on `feature/b` written after a `repo` source of its URL
- **AND** the config is changed as the upgrade note says: the `repo` source with no `branch`, and a `repo` source for the URL listing only the non-default branch `feature/b` in `branches`
- **WHEN** SemSource boots
- **THEN** no collision is reported, the clone pulls the default branch in the checkout, and `feature/b` is ingested from its own worktree

#### Scenario: semsource add refuses a second branch without writing the file
- **GIVEN** a config file with a `repo` source for a URL with no `branch`
- **WHEN** `semsource add` adds a `git` source for the same URL with `branch: feature/b`
- **THEN** it fails naming both entries and branches
- **AND** the file's bytes and `config_revision` are unchanged

#### Scenario: A runtime add on a branch under a discovered clone's name is refused
- **GIVEN** a running deployment whose remote multi-branch source's clone runs under a name boot discovery owns, stored with its resolved default branch
- **WHEN** an `add_source` request adds a `git` source for the same URL with `branch: main` or `branch: feature/b`
- **THEN** the reply carries error code `validation_failed` naming the clone, and the desired manifest is unchanged
- **AND** the same request with no `branch` is admitted as today

#### Scenario: A runtime add with another branch updates an ordinary source
- **GIVEN** a running deployment with a `git` source for a URL on `main` that boot discovery does not own
- **WHEN** an `add_source` request adds a `git` source for the same URL with `branch: feature/b`
- **THEN** it replaces that source's git component as today

#### Scenario: An admitted single-branch source keeps its checkout and identity
- **GIVEN** a deployment whose only source for a URL is a `repo` source with `branch: feature/b`, seeded before the upgrade
- **WHEN** the upgraded SemSource boots
- **THEN** no collision is reported, the source uses the same checkout without cloning, and its instance names and entity IDs are unchanged

