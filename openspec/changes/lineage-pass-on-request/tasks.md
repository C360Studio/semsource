# The version-lineage pass is documented as running only on request: tasks

## 1. Approval

- [ ] 1.1 Hold: OPEN-Q proposal awaits owner approval

## 2. Documents and text

- [x] 2.1 `versioned-source-supersession`: rewrite the Purpose to match the delta; the Requirements follow on archive.
- [x] 2.2 README *Config File*: two versions give `code_changes`; lineage edges come only from a requested pass;
  no version is guaranteed to be listed first; name #756.
- [x] 2.3 ROADMAP: correct the *Versioned source retention* bullet and add a known-limits line naming #756.
- [x] 2.4 ADR-0008 status note: the edges and demotion are implemented but run only on request (#756).
- [x] 2.5 `add_source` `version` description in `processor/mcp-gateway/tools.go`, with any test or golden that
  quotes it.
- [x] 2.6 The two comments in `cmd/semsource/run.go` say the pass runs only on request and drop the `interval` offer.

## 3. Test and checks

- [x] 3.1 `cmd/semsource/run_test.go`: the default `supersession` component config enables no periodic pass. The
  test fails when an `interval` is added to that config.
- [x] 3.2 `task lint`, `go test ./...`, `task spec:check`, and the supersession integration tests pass. No gate
  file is changed.

## 4. Review round 1 (record at e4f3cc4)

- [x] 4.1 No text promises that the current version ranks first: delta, Purpose, README, ROADMAP, ADR-0008 note, and
  the comments in `source/ast/vocabulary.go` and `source/ast/salience_test.go`.
- [x] 4.2 The delta scopes links to what the requested pass listed and names #497.
- [x] 4.3 README calls the handle's version a hint and names `code.artifact.version` as the exact value.
- [x] 4.4 README, ROADMAP and the delta name #761 where they point to `code_changes`.

## 5. Archive

- [ ] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
