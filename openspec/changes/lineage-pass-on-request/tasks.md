# The version-lineage pass is documented as running only on request: tasks

## 1. Approval

- [ ] 1.1 Hold: OPEN-Q proposal awaits owner approval

## 2. Documents and text

- [ ] 2.1 `versioned-source-supersession`: rewrite the Purpose to match the delta; the Requirements follow on archive.
- [ ] 2.2 README *Config File*: two versions give `code_changes`; lineage edges come only from a requested pass;
  either version may be listed first; name #756.
- [ ] 2.3 ROADMAP: correct the *Versioned source retention* bullet and add a known-limits line naming #756.
- [ ] 2.4 ADR-0008 status note: the edges and demotion are implemented but run only on request (#756).
- [ ] 2.5 `add_source` `version` description in `processor/mcp-gateway/tools.go`, with any test or golden that
  quotes it.
- [ ] 2.6 The two comments in `cmd/semsource/run.go` say the pass runs only on request and drop the `interval` offer.

## 3. Test and checks

- [ ] 3.1 `cmd/semsource/run_test.go`: the default `supersession` component config enables no periodic pass. The
  test fails when an `interval` is added to that config.
- [ ] 3.2 `task lint`, `go test ./...`, `task spec:check`, and the supersession integration tests pass. No gate
  file is changed.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
