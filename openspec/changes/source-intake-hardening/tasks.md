Every new or modified test carries a `// spec:` citation of the requirement it proves and asserts literal expected
values (a status code, an error code, a header string, an entity path), never a value computed by the code under test.

## 0. Approval

- [x] 0.1 Owner approved 2026-11-30 in the Enjoy conversation, accepting the recommended answer to each of the three open questions in `design.md` (refuse a schemeless URL; test redirects first; refuse an embedded password); the Approved-by line was entered at their instruction (#329 precedent).

## 1. Git URL validation (D1, D2)

- [x] 1.1 Test first, additive: a table test for a `config` git-URL validator. Premise: the only validator is uncalled (`handler/git/handler.go:22-27`, `:427-446`; test `handler/git/handler_test.go:83-107`). Check: `go test -run TestValidateGitURL ./config/` accepts exactly `https://github.com/acme/widgets.git`, `ssh://git@github.com/acme/widgets.git`, `git@github.com:acme/widgets.git` and refuses one literal case for each refused class in D1 and D2 (and Open Question 3 if ruled in), each with an error naming the accepted forms.
- [x] 1.2 Additive: add the validator to `config`, delete `handler/git.ValidateGitURL`, `allowedProtocols` and its test. Premise: as 1.1. Check: 1.1 passes; `go build ./...`.
- [x] 1.3 Test first, additive: `workspace` refuses a URL beginning with a hyphen and passes `--` before the URL. Premise: `workspace/workspace.go:189-198` (`clone`), `:292` (`ls-remote`), neither separates options from the URL; `:269-274` already does it for branches. Check: a test puts a stub `git` first on `PATH` that records its arguments; `EnsureRepo` and `ResolveDefaultBranch` with a hyphen-led URL return an error and the stub's record file does not exist; with an accepted URL the recorded arguments contain `--` immediately before the URL.
- [x] 1.4 Implement 1.3.
- [x] 1.5 Breaking, own commit: call the validator from `SourceEntry.Validate` for `git` and `repo` whenever `url` is set, and from the git-source component's `Validate`. Premise: `config/source.go:280-292`, `processor/git-source/config.go:64-70`. Check: new tests in `config` (load fails with the literal accepted-forms message for a schemeless URL), `internal/sourcespawn` (`Add` returns code `VALIDATION_FAILED`, the fake store has zero writes, the stub `git` was never run) and `processor/source-manifest` (HTTP add returns 400 with `VALIDATION_FAILED`).
- [x] 1.6 Move fixtures and examples to accepted forms. Premise: schemeless URLs at `config/loader_test.go:19,121,144,162,181,209,228`, `cmd/semsource/composition_fingerprint_test.go:54`, `cli/sources_test.go:18`, `cli/remove_test.go:16`, `README.md:123`, `configs/semsource-example.json:6`; a local path as URL at `internal/sourcespawn/sourcespawn_test.go:246,315,360`. The three spawn tests need a remote git can reach over https: serve a bare fixture repository from an `httptest` TLS server and trust its certificate in the test's git environment; if that proves unworkable, say so on the PR and move the default-branch assertions to `workspace/default_branch_test.go`, which keeps its local-path remotes (D1-A). Check: `grep -rnE '"url": *"github\.com|URL: *"github\.com' --include='*.go' --include='*.json' --include='*.md' . ` prints nothing outside `openspec/changes/archive`; `go test ./config/... ./cli/... ./cmd/... ./internal/sourcespawn/...`.
- [x] 1.7 Test: the system slug is unchanged by adding the scheme. Premise: `entityid/entityid.go:132-137`, `workspace/workspace.go:162-181`. Check: both functions return the literal `github-com-acme-gcs` for `https://github.com/acme/gcs`.
- [x] 1.8 Test first (owner ruling 2026-11-30, D1 adopter seam): `init --quick` (through `buildDetectedSources`) in a repository with no `origin` writes the git source with the repository's absolute `path` and no `url`, and the configuration loads; with a remote, `url` is unchanged. The git wizard writes a typed local path, or its no-remote default, as an absolute `path`, and a typed remote as `url` only in an accepted form; a refused form is rejected with the validator's message and interactive init writes nothing. Premise: `cli/detect.go:113-126` (`resolvableGitURL` fell back to the absolute path as `url`), `cli/wizard.go:125-133`, `cli/wizard_git.go:25-55`; `repoSlug` (`handler/git/handler.go:516`) gives `"."` the slug `-`, so the path is absolute. Check: `go test -run 'TestInitQuick_RecordsTheGitSourceByRemoteOrByPath|TestGitWizard_RecordsALocalRepositoryByPathAndARemoteByURL|TestInit_WritesNothingWhenTheGitWizardRefusesAURL' ./cli/`; the no-remote system slug is the literal `widgets`, the remote one `git-example-com-acme-widgets`.
- [x] 1.9 Breaking, own commit together with 1.8's tests so it is green: implement 1.8 (`resolvableGitURL` becomes `localRepoPath`) and move the e2e quick-start assertion from a non-empty `url` to the fixture's `path`. Check: 1.8 passes; `go test -tags=e2e -run TestE2E_NativeQuickStart ./test/e2e/`.
- [x] 1.10 Docs: the beta.12 adoption note (item 3 and the entity-ID section) and the ROADMAP beta.12 bullets say an install that `init` created in a repository with no remote gets new git entity IDs and re-ingests its history once. Check: `grep -n "no remote" docs/integration/beta12-adoption-note.md ROADMAP.md`.

## 2. Git token scope (D3)

- [x] 2.1 Test first: token delivery by host. Premise: `workspace/workspace.go:247-266` scopes to the URL's own host over http or https and is unscoped otherwise; the existing delivery tests use plain http (`processor/git-source/token_delivery_test.go:29-39`, `internal/sourcespawn/token_delivery_test.go:23-31`). Check: with two `httptest` TLS remotes and the token `probe-token`, the listed remote records the header `bearer probe-token`; the unlisted remote records only empty `Authorization` values; with the hosts variable unset neither local remote receives it; with an ssh URL the injected git configuration holds no unscoped header key.
- [x] 2.2 Breaking, own commit: add `config.GitTokenHosts()` beside `GitToken` (`config/config.go:169-180`), carry the hosts in `workspace.Options` (`workspace/workspace.go:16-29`), rewrite `applyAuth`, and pass them at `internal/sourcespawn/components.go:173` and `handler/git/handler.go:370` (from `processor/git-source/component.go:133`). Check: 2.1 passes; the two existing delivery tests pass over TLS with their host listed.
- [x] 2.3 Open Question 2: a test where a listed remote redirects to an unlisted one. Check: the unlisted remote records no `bearer probe-token`; if it does, apply the ruled answer and re-run.

## 3. Symbolic links (D4)

- [x] 3.1 Test first, per source (ast, doc, cfgfile, image, video, audio): a root with one regular file, one link to a file outside the root whose content is the literal `OUTSIDE-MARKER`, and one link to the regular file. Premise: the walk and read sites in design Context ("Links"). Check: entities exist for the regular file's path and the inward link's path; no entity's path, body or hash derives from `OUTSIDE-MARKER`; the skip count is 1. A second case configures the root through a link and expects the regular file's entity.
- [x] 3.2 Add the leaf containment helper and call it at every walk site in design Context. Check: 3.1 passes for the initial ingest.
- [x] 3.3 Test first, then implement, the watch read paths. Premise: `handler/internal/fswatcher/fswatcher.go:368-376`, `handler/cfgfile/handler.go:290`, `source/ast/watcher.go:448-455`, and the media watchers (`handler/{image,video,audio}/watcher.go:113`). Check: creating an outward link in a watched root produces no change event before a later regular-file event arrives (the regular file is the synchronization point; no sleeps); run with `-race`.
- [x] 3.4 Test first, then implement: `sourceallow.Enforce` resolves links. Premise: `internal/sourceallow/sourceallow.go:22-48`, `:59-66`. Check: the four scenarios of the `source-lifecycle` requirement, each asserting the literal error text or nil.

## 4. HTTP content type (D5)

- [x] 4.1 Test first, then implement. Premise: `processor/source-manifest/http_sources.go:44-58` decodes without reading `Content-Type`; the test helper `doJSON` (`http_sources_test.go`) sets none. Check: no header and `text/plain` return 415 and the fake store has zero writes; `application/json; charset=utf-8` returns 200; an unauthenticated request still returns 401.

## 5. Documents

- [x] 5.1 `docs/integration/beta12-adoption-note.md` "What you must do" (`:8`): the refused URL forms and the fix; `SEMSOURCE_GIT_TOKEN_HOSTS` and who must set it. `README.md`: the credentials section (`:446-456`), the `source_roots` row (`:435`) and the add example (`:123`). `ROADMAP.md`: one bullet under beta.12 (`:50`). Check: `task lint`; each document names the variable and the three accepted URL forms; no document contains a refused URL as a working example.

## 6. Verify

- [ ] 6.1 `task lint`; `go test ./...`; `go test -race -count=1 -tags=integration ./config/... ./workspace/... ./internal/sourceallow/... ./internal/sourcespawn/... ./handler/... ./source/ast/... ./processor/ast-source/... ./processor/git-source/... ./processor/source-manifest/... ./processor/mcp-gateway/... ./cmd/semsource/...`; `task verify` (spec citations); `go test -tags=e2e ./test/e2e/`. Check: all exit 0, output quoted on the PR.
- [x] 6.2 `openspec validate source-intake-hardening --strict` and `task spec:check`. Check: both exit 0.

## 7. Archive

- [ ] 7.1 Archive the change in a document-only commit after the approving review record: sync the three spec deltas, widen the `asset-ingestion-guards` Purpose beyond the AST source, `git mv` to `openspec/changes/archive/`. Check: `openspec validate --all --strict`.
