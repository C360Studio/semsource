## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Confirmation

- [ ] 1.1 Test first (unit, fake prefix querier and fake exact reader), expected values as literals: a pair whose `to` entity the listing omits is classified from both bodies and not counted `removed`; the mirror for `from`/`added`; a miss on a Go function confirms the entry with no note; a Go method moved from receiver `A` to `B` in one file, `to` side omitted, stays `removed` and counted unconfirmed on a miss; an ID shortened by `entityid.Build` (including one whose trimmed leaf ends below the cap) is unconfirmed on a miss; a non-Go symbol is unconfirmed on a miss; a version whose only entity was omitted is recovered instead of the missing-version note; a failed read and a spent budget each leave the entry unconfirmed and give the count in the note; a hit under a different correspondence key joins the diff, an entry it creates is counted unconfirmed, and the original entry still needs its own proof.
- [ ] 1.2 Derive the recovery ID (system segment swap via `entityid.ScopedSystemSlug`, only when the present system segment matches) and the proof predicate (Go, not a method, present and derived IDs equal to `entityid.Build` of the key with no scope and no shortening).
- [ ] 1.3 Read derived IDs through `mutClient.ReadAuthoritative`, at most 2,000 per request, honouring the request context, before the missing-version return; incorporate hits and diff once more; add the unconfirmed note. `// shortcut:` naming C360Studio/semengine#821 and the Go-only proof.

## 2. Verify

- [ ] 2.1 `task verify`; `go test -race -count=1 ./processor/supersession/...`; `go test -race -count=1 -tags=integration ./processor/supersession/...`; `ateam test-spec`.
- [ ] 2.2 Archive this change after the approving review record.
