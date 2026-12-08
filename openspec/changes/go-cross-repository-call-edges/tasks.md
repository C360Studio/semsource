# Go calls into another indexed repository link to that repository's symbol — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
- [x] 0.2 Owner (or judge) approves the revised `proposal.md`, `design.md` (§ Round-limit read: R1-A, R2-A, R3-A,
  main's module cache kept with its own issue) and spec deltas.
- [x] 0.3 Owner (or judge) approves the revised `proposal.md` and spec deltas for the round-6 fail-closed narrowing
  (workspaces, covering replacements and uninspectable packages withhold the link; the Go function and method note).

## 1. Repro (each fails on main unless marked a guard)

The fixture is two temp repositories:

- `engine` has root `go.mod` `example.org/engine` and package `natsclient` with `type Client struct{}`,
  `func (c *Client) SubscribeForRequests()` and `func NewClient() *Client`.
- `app` has `go.mod` `example.org/app`, a `Component` with field `client *natsclient.Client`, and its own
  `type Client struct{}` with a method `SubscribeForRequests`.
- A second pair at their own checkout roots: `sdk` (`go.mod` `example.org/sdk`, no `v2/` directory) and `sdkv2`
  (`go.mod` `example.org/sdk/v2`, root package `sdkv2` with `type Client struct{}`, `func (c *Client) Close()` and
  `func NewClient() *Client`).

- [x] 1.1 With `engine`'s snapshot visible to `app`, `c.client.SubscribeForRequests()` in `app` emits a `calls` edge
  equal to the method ID `engine`'s pass admitted. Premise: `methodImportDir` refuses the import (`gomod.go:113`).
  Test: `TestCrossRepositoryCalls/method_through_field`.
- [x] 1.2 `natsclient.NewClient()` targets `engine`'s admitted function ID, not `external:`. With a second
  declaration of `NewClient` in `engine` (two files, or one constrained file), it stays `external:`. Premise:
  `parser.go:597`. Test: `.../package_function_unique`.
- [x] 1.3 `c := natsclient.NewClient(); c.SubscribeForRequests()` in `app` targets `engine`'s method, never `app`'s
  same-named `Client` (#577 path, `locals.go:96,162,203`). Test: `.../peer_constructor_same_named_type`.
- [x] 1.3a In `sdk`, `sdkv2.NewClient()` targets the ID `sdkv2`'s pass published, and `c := sdkv2.NewClient();
  c.Close()` targets `sdkv2`'s `Close`. Premise: `inRepoImportDir` maps `example.org/sdk/v2` to the absent local
  `v2` on the prefix alone (`gomod.go:97-123`), so the call stays `external:`. With a local `v2/` package
  present but its symbol missing, the local result is kept. Test: `.../prefix_inferred_dir_is_not_local`.
- [x] 1.4 Guard (passes on main). Each of these emits no edge (a function call stays `external:`): a symbol
  `engine` does not declare; one in an excluded dir, an over-cap file or `engine`'s fold set; a nested module
  inside `engine`; a module path two registrations claim; a prefix that is not slash-delimited; and a peer under
  another authority. Test: `.../no_edge_without_an_admitted_target`.
- [x] 1.5 Guard: with no registration, every existing `source/ast/golang` test passes unchanged.
- [x] 1.6 Reconciliation, with `app`'s bytes unchanged throughout. Test: `TestPeerReconciliation` in
  `processor/ast-source`.
  - Rename: `engine` renames `SubscribeForRequests` and completes a pass. After the rename and the caller's
    reconciling pass, the retained old target loses the caller and the renamed target has no such caller.
  - Move: `engine` moves the same receiver and method name to a different defining file and completes a pass. Its
    admitted ID changes, and after `app`'s reconciling pass the caller has moved from the old ID to the new one.
- [x] 1.7 `code_impact`: a `caller` whose repository differs from the seed's carries `linked_by`. Neither a
  same-repository caller nor a cross-system `implemented_by` or `referenced_by` entry does. Test:
  `TestImpactCallersLinkedByAcrossRepositories`.
- [x] 1.8 Registry, under `-race` with explicit synchronization (no sleeps). Test: `TestPeerRegistry`, with these
  subtests:
  - startup: no view before the peer's first successful pass; a view once it completes;
  - publication gate: a refused first publication leaves the path unavailable, and its ID is exposed only after a
    successful retry; a refused or cancelled later pass keeps the previous view;
  - two roots in one component: `app` and `engine` under one AST source link to each other;
  - concurrent refresh: a consumer pass reads while the peer swaps views;
  - stop/replacement: a late `Stop` of an old component leaves its replacement registered;
  - duplicate claims;
  - authority isolation;
  - a frozen peer whose checkout gains a function and is then deleted: the consumer links by the view, not disk.

## 2. Implementation

- [x] 2.1 `source/ast/golang`: build a declaration view from a pass's admitted entities and package scans (types
  bound to an (import path, name) pair). Add a second package-location kind (peer view, import path) on the call
  paths only: `callNameToEntityID`, `resolveMethodCall`, `initializerFunc`, `resultType` and `uniqueTypeDir`.
  Install a peer lookup hook in the style of `SetDirAdmission` (design D1, D3).
- [x] 2.2 `processor/ast-source`: a process-wide registry keyed by authority, with registrations identified by
  path watcher. Build the candidate from the folded pass. Install it only once the pass completes and all required
  declaration publications have been accepted by the existing publisher. On cancellation or refusal, keep the
  previous successful view, or leave the path unavailable before its first success. `Stop` removes its
  component's registrations; each consumer pass reads the registry once, excluding only its own path (design D2).
- [x] 2.3 `processor/code-context`: `linked_by` on `caller` dependents whose system differs from the seed's
  (design D4).

## 3. Verification

- [x] 3.1 Run `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/... ./source/ast/...`, `task spec:check` and `ateam test-spec --base origin/main`.
- [x] 3.2 Each of these overlay mutants is caught:
  - the peer hook is ignored;
  - the consumer's own registration is eligible;
  - a sibling path in the same component is excluded;
  - a view is installed despite a refused publication;
  - two claimants are accepted;
  - prefix matching is not slash-delimited;
  - the authority filter is skipped;
  - a non-unique function is accepted;
  - the view reads disk instead of admitted IDs;
  - `Stop` removes registrations of another component's watchers;
  - `linked_by` is put on a non-caller role.
- [x] 3.3 Specialist reviews: `graph-event-reviewer` (edge targets, identity, reconciliation) and
  `go-component-reviewer` (registry lifecycle) on the diff. Findings are fixed or answered.
- [x] 3.4 Acceptance on a two-repository local stack (semengine and semsource checkouts): `code_impact
  {"query": "SubscribeForRequests"}` on `(*natsclient.Client).SubscribeForRequests` lists the caller
  `(*Component).subscribeVerb`, identified by repository `github-com-c360studio-semsource` and path
  `processor/code-context/component.go`, with `linked_by`. At `036823a` the check verifies its reported
  declaration start, 281, and the call at 283 within that declaration. The mini re-check stays with #544 DoD 3.

## 3R1. Review round 1 (REQUEST CHANGES, record 7528234850)

- [x] 3R1.1 A peer's view admits a function, method or type only when the pass published its ID from the declaring
  file, so a declaration folded onto another file's ID, or a type stripped by the symbol cap, serves nothing and is no
  field hop. Test: `TestPeerViewAdmission/folded_declarations_keep_their_own_file`, `.../capped_type_is_no_hop`.
- [x] 3R1.2 A candidate view whose parsed files changed before it was built (an edit inside the pass) is withheld and
  the previous view kept. Test: `TestPeerViewAdmission/edit_inside_the_pass_withholds_the_view`.
- [x] 3R1.3 A qualifier that binds by declared package names to exactly one peer-served import resolves there before
  the legacy last-segment lookup, and an unadmitted peer function's marker names the bound import. Test:
  `TestCrossRepositoryCalls_PeerBindingBeforeLastSegment` (blank, dot, aliased and differently named local imports).
- [x] 3R1.4 Non-blocking: the parser drops its peer lookup after each parse.

## 3R2. Review round 2 (REQUEST CHANGES, record 7528949630)

- [x] 3R2.1 The view is built only from what the pass's parses read: each production file's declarations (bodies
  dropped), content hash and module origin are captured at parse time, and the view assembles packages from them
  with no disk read (closing the late `os.ReadFile` outside source-root confinement). A size+mtime-preserving edit
  before a clean sweep, a file removed after its parse, a module line changed after a parse, and an unreadable root
  after the walk are each served consistently with the pass. Test: `TestPeerViewAdmission`
  (`same_size_and_mtime_edit_before_a_clean_sweep`,
  `package_file_vanishes_after_its_parse`, `module_line_changed_after_parse`, `view_reads_nothing_after_the_walk`,
  `edit_inside_the_pass_serves_what_the_pass_parsed`).
- [x] 3R2.2 A candidate whose captures do not describe one pass (a watch parse came between, or the files disagree on
  the root module) is withheld and the previous view kept. Reversed by 3R3.7: under R1-A a watch parse inside a pass
  no longer withholds the view. Test: `.../watch_parse_inside_the_pass_withholds_the_view`,
  `.../module_line_changed_after_parse`.

## 3R3. Round-limit read (round 3 record 7529594916; judge ruling 7529660388; design.md § Round-limit read)

Repro first: each test below fails at `edd9345` unless marked a guard.

- [x] 3R3.1 Finding 1, watch case. The pass parses `api.go` under `example.org/engine`; the module line then changes
  to `example.org/engine-v2` and a watch parse of the unchanged `api.go` runs before the view installs. A caller
  under `example.org/engine` links, and one under `example.org/engine-v2` stays external (R1-A, R2-A).
- [x] 3R3.2 Finding 1, clean-sweep case. `go.mod`'s module line is replaced keeping its size and mtime, then a clean
  sweep runs. A caller under the new name links, and one under the old name stays external (R2-A).
- [x] 3R3.3 Finding 2. A generated Go file the asset guard publishes file-only, in another directory and in the
  served package, supplies no target. `SubscribeForRequests` links on the seed and refreshes on later sweeps, also
  when the guarded file is added after a good seed (R3-A).
- [x] 3R3.4 Finding 3. A second root declaring the same module with only tests, and one with only `go.mod`: the
  caller stays unresolved; after that root's source stops, the caller's next pass links (R2-A).
- [x] 3R3.5a Caller rename (approval judge ruling 7529962718). The calling checkout declares `example.org/one` with
  `api.Run`; a separately indexed checkout declares `example.org/two` with its own `api.Run`. With the caller's
  parser warm, its `go.mod` becomes `module example.org/two` (size and mtime kept) and its import
  `example.org/two/api`. On a full pass and on a watch parse, `api.Run()` emits no edge to the other checkout's
  `Run`; the existing absent-local-package case (`.../prefix_inferred_dir_is_not_local`) still links.
- [x] 3R3.5 Finding 4 as a regression test: 64 files created, watch-parsed and deleted in one directory leave the
  parser holding no declarations for them (R1-A). No follow-up issue.

Implementation:

- [x] 3R3.6 R1-A. For a parse a walk started (walk scope), the Go parser attaches the declaration skeleton and the
  file's module directory to the `ParseResult` it returns. `BuildView` reads the pass's results and nothing else.
  Remove `passFiles`, the hash join and the inconsistent-pass withhold. A directory whose files disagree on their
  module directory serves no package; the rest of the view installs.
- [x] 3R3.7 Reverse 3R2.2: a watch parse inside a pass no longer withholds the view. Update
  `TestPeerViewAdmission/watch_parse_inside_the_pass_withholds_the_view` to assert the view serves what the pass
  parsed.
- [x] 3R3.8 R2-A. Each pass reads the root `go.mod` once before its walk, confined as `gomod.go` confines it and
  uncached. Its module path is the view's claim even with no eligible declaration. An absent `go.mod` withdraws the
  registration; one that exists and cannot be read fails the pass, keeping the previous view.
- [x] 3R3.9 R3-A. A file-only Go result supplies nothing, and the rest of its package is served.
- [x] 3R3.9a Before attributing a call to another checkout, establish that the calling file's own module has no
  package at that import, using the root module claim the pass read (3R3.8) when the file belongs to the root
  module. A stale local-cache miss alone never authorizes a peer edge, including on a watch parse (3R3.5a).
- [x] 3R3.10 File an issue for main's size-and-mtime module cache on in-repository (local) resolution, which this
  change keeps, naming the clean-sweep probe as its reproduction. Filed as #630.

Verification:

- [x] 3R3.11 Re-run task 3.1's checks, overlay mutants for each new branch (claim-only owner, file-only result,
  watch parse outside a pass, uncached root read, caller's own-module check), the two-repository acceptance, and
  request a fresh review.

## 3R4. Review round 4 (REQUEST CHANGES, record 7530979752; judge ruling 7531034217)

- [x] 3R4.1 Finding 1. Peer eligibility is decided from current module evidence for the caller and for the directory
  an import names (`importIsLocal`), not the module cache, before any target is chosen, including `locateType`'s
  early return. Verified for a function, a constructor and a method, on a full pass and a watch parse
  (`TestPeerOwnership`). The peer links for the nested `api/go.mod` workspace and for a caller whose renamed module
  no longer owns its old import. The caller's own package stays local after permission recovery, at the root and in
  a nested module, and while the go.mod is unreadable. The peer link returns after recovery. #630 keeps the
  local-only cache limit.
- [x] 3R4.2 Finding 2. The module path is read with Go's module-file grammar (`golang.org/x/mod/modfile`). A
  parenthesised or quoted and escaped claim-only root suppresses the ambiguous link, and stopping it restores the
  link (`TestModulePathSpellings`, `TestPeerRoundLimit/claim_only_root_is_an_owner`).
- [x] 3R4.3 Finding 3. A manifest lookup or read error keeps the last good view, and the read goes through `os.Root`.
  Only a missing file, a dangling link, or a link confirmed to resolve outside the root withdraws the view
  (`TestPeerOwnership/linked_manifest_lookup_error_keeps_the_view`).
- [x] 3R4.4 Specialist follow-ups on 54bab86. A caller in a nested module that reaches the repository's root module
  through replace keeps the repository's own package
  (`TestPeerOwnership/nested_caller_importing_the_root_module_stays_local`). An absolute link to a go.mod inside the
  root is read through `os.Root` at the resolved root. An absolute directory is not walked.

## 3R5. Review round 5 (REQUEST CHANGES, record 7532004921; judge ruling 7532080306: confirmed ownership only)

- [x] 3R5.1 Nested module. A directory a nested go.mod holds supplies the import when that module's current path and
  the directory's path within it spell the import (`replace => ./api` from the root, `=> ../api` from `tools/`); the
  call stays local. A nested module declaring an unrelated path keeps the peer link
  (`TestPeerConfirmedOwnership/nested_module_supplying_the_import_stays_local`,
  `TestPeerOwnership/nested_module_directory_is_not_the_callers`).
- [x] 3R5.2 Failed scan. A local package scan that could not read the directory or one of its production files is
  never cached and leaves ownership unknown, so no peer is chosen. Once the file can be read again, or is repaired
  with size and mtime kept, the caller resolves locally
  (`TestPeerConfirmedOwnership/failed_local_scan_withholds_the_peer_until_it_recovers`). A confirmed-absent local
  package still permits a unique peer (`TestCrossRepositoryCalls`, `TestPeerRegistry`).
- [x] 3R5.3 Binding. `uniqueBinding` settles an unaliased import's owner from current evidence before comparing its
  declared name, and an import of unknown ownership binds nothing
  (`TestPeerConfirmedOwnership/binding_settles_the_owner_before_the_name`, with `sdk.Run` as the positive control).
- [x] 3R5.4 Producer. A pass captures each file's module with `currentModuleDir`; a file of unknown ownership withholds
  its directory (`TestPeerConfirmedOwnership/producer_publishes_by_current_module_ownership`).
- [x] 3R5.5 Specialist follow-ups on 2cb61b5.
  - A module path the caller's or the root go.mod replaces with a directory is local: the major-version nested module
    (`replace example.org/one/api/v2 => ./api`) and an unrelated path (`replace example.org/sdk => ./third_party/sdk`)
    keep their calls local, and removing the replace restores the peer link. A go.mod whose replace directives cannot
    be read withholds the peer (`TestPeerConfirmedOwnership/module_replaced_with_a_directory_stays_local`,
    `.../unreadable_replace_directives_withhold_the_peer`).
  - The nested-module and root-module rules also hold in a go.work workspace without replace.
  - A failed scan is kept for the rest of its walk, not rescanned by every sibling, and retried by the next pass. Its
    table is fetched when a parse starts, outside any walk-scope build (`TestDeterminism_RepoCorpus` hung without
    that).
  - An import of unknown ownership no longer unbinds the file's other qualifiers.

## 3R6. Review round 6 (REQUEST CHANGES, record 7533456156; judge ruling 7533520338: fail-closed narrowing)

- [x] 3R6.1 A caller under a `go.work` (its directory or any above) gets no peer edge, and its affected lookups stay
  unresolved through function, constructor and method resolution, so the legacy local lookup cannot mint an ID from
  a directory inferred from the import path. Full and watch parses.
- [x] 3R6.2 An import covered by a `replace` in the caller's own module on the imported path or a slash-delimited
  parent (any target, any version, module-to-module included) is withheld the same way; an unrelated `replace`
  leaves other imports eligible. Presence and path coverage only: remove `replacedLocally`'s directory inference.
- [x] 3R6.3 The package-directory and candidate-file guards treat a link that cannot be resolved as a failed scan
  (ownership unknown, retried); a confirmed outside, absent or dangling target keeps its exclusion. Recovery needs no
  source edit.
- [x] 3R6.4 Go function and method seeds carry the cross-repository `dependents.note` (zero-caller and mixed pages,
  healthy and failed reads); `complete` and `linked_by` are unchanged.
- [x] 3R6.5 Verify: the round-6 fixtures (sibling `replace`, in-repo fork, workspace `use` and workspace `replace`,
  version-scoped `replace`, the unreadable linked file) carry neither wrong ID on full and watch parses; positive
  controls `subscribeVerb` -> `SubscribeForRequests` and an unaffected import with a unique peer still link; the
  note on the reply.
- [x] 3R6.6 Specialist follow-ups on 161d996. A withheld import resolves locally only to a package directly in the
  caller's own module (`ownModulePackage`); a nested module whose path matches the import, under a replace pointing
  elsewhere, no longer lends its declarations
  (`TestPeerFailClosed/replace_of_the_import_gives_neither_the_peer_nor_the_decoy/*_matching_path`, failing at
  161d996). The caller's own packages still resolve under a workspace
  (`.../own_module_package_still_resolves_under_a_workspace`). `GOWORK` and a silent above-root workspace are marked
  as a shortcut.

## 3R7. Review round 7 (REQUEST CHANGES, record 7534454736; judge ruling 7534523549: only finding 3 blocks)

- [x] 3R7.1 A source configured through a symbolic link: `findWorkspace` also checks the resolved caller directory's
  ancestors when they differ from the configured path's, and withholds when the directory cannot be resolved; entity
  IDs keep the configured path (`TestPeerFailClosed/linked_source_root_under_a_physical_workspace_withholds_the_peer`,
  failing at 1713d45, with the same linked root and no go.work as the positive control). Findings 1 and 2, which
  main shares, are follow-up issues #641 and #642 for the local Go resolver.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
