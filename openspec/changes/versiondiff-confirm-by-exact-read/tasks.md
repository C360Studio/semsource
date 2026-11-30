## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Confirmation

- [ ] 1.1 Test first (unit, fake prefix querier and fake exact reader): a pair whose `to` entity the listing omits is classified from both bodies and not counted `removed`; the mirror for `from`/`added`; a not-found read confirms the entry with no note; an underivable ID, a failed read, and a spent budget each leave the entry unconfirmed and give the count in the note; an entity found under a different correspondence key joins the diff and an entry it creates is counted unconfirmed.
- [ ] 1.2 Derive the other side's ID (system segment swap via `entityid.ScopedSystemSlug`; refuse when the present system segment does not match or either ID is at the `entityid.Build` length cap).
- [ ] 1.3 Read derived IDs through `mutClient.ReadAuthoritative`, at most 2,000 per request, honouring the request context; incorporate found entities and diff once more; add the unconfirmed note. `// shortcut:` naming C360Studio/semengine#821.

## 2. Verify

- [ ] 2.1 `task verify`; `go test -race -count=1 ./processor/supersession/...`; `go test -race -count=1 -tags=integration ./processor/supersession/...`; `ateam test-spec`.
- [ ] 2.2 Archive this change after the approving review record.
