## 0. Approval

- [x] 0.1 Judge approved `proposal.md`.

## 1. Confirmation

- [x] 1.1 Test first (unit, fake prefix querier and fake exact reader), expected values as literals: a pair whose `to` entity the listing omits is classified from both bodies and not counted `removed`; the mirror for `from`/`added`; a miss on a Go function confirms the entry with no note; a Go method moved from receiver `A` to `B` in one file, `to` side omitted, stays `removed` and counted unconfirmed on a miss; an ID shortened by `entityid.Build` (including one whose trimmed leaf ends below the cap) is unconfirmed on a miss; a non-Go symbol is unconfirmed on a miss; a version whose only entity was omitted is recovered instead of the missing-version note; a failed read and a spent budget each leave the entry unconfirmed and give the count in the note; a hit under a different correspondence key joins the diff, an entry it creates is counted unconfirmed, and the original entry still needs its own proof.
- [x] 1.2 Derive the recovery ID (system segment swap via `entityid.ScopedSystemSlug`, only when the present system segment matches) and the proof predicate (Go, not a method, present and derived IDs equal to `entityid.Build` of the key with no scope and no shortening).
- [x] 1.3 Read derived IDs through `mutClient.ReadAuthoritative`, at most 2,000 per request, honouring the request context, before the missing-version return; incorporate hits and diff once more; add the unconfirmed note. `// shortcut:` naming C360Studio/semengine#821 and the Go-only proof.

## 3. Review round 1 (REQUEST CHANGES at 6696ef1)

- [x] 3.1 Test first: a system-scoped prefix makes zero reads and reports no sibling entity. Exact reads skip any derived ID outside the configured prefix (the page validator's exact-or-dot-descendant rule, now shared as `inPrefix`); such an entry is absent by configuration.
- [x] 3.2 Test first: with one read left, a function `Run` and a method `T.Run` in one file give the read to the lower present ID on every call, with fixed counts. Confirmation targets are sorted by present entity ID before the budget is spent.
- [ ] 3.3 Finding 3 (an omitted true addition leaves no caveat) changes the approved note behaviour; the options are on the PR. Hold: OPEN-Q review finding 3 awaits a ruling

## 2. Verify

- [x] 2.1 `task verify`; `go test -race -count=1 ./processor/supersession/...`; `go test -race -count=1 -tags=integration ./processor/supersession/...`; `ateam test-spec`.
- [ ] 2.2 Archive this change after the approving review record.
