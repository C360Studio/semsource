# Record that an entity failed for good after admission is resent only on a change or a restart — tasks

## 1. Spec and docs

- [x] 1.1 MODIFIED delta for *Source status reflects delivery truth* adding the scenario; check it against
  `internal/entitypub/publisher.go` `drainBatch` and `processor/ast-source/resolution.go:124`;
  `openspec validate --all --strict`, `task spec:check`.
- [x] 1.2 `docs/QUICKSTART.md` troubleshooting row names the restart remedy.
- [x] 1.3 File the follow-up issue (#894), unplaced.

## 2. Archive

- [x] 2.1 Archive the change after the approving review record.
