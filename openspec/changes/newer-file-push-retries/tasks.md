# An interrupted push of a newer file is retried at the next boot — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests

- [x] 1.1 `TestIntegrationNewerFileReplacesRetainedComponents`: SemEngine's removal warning names the dropped component on
  the first boot with the newer file and is absent on the next; our own clean-up removes nothing. Done in `bc0c32fb`.
- [x] 1.2 `TestIntegrationPruneFailureDoesNotFailTheBoot`: with our clean-up made to fail, the boot succeeds with one
  warning, the component is gone, and the next boot neither runs it nor warns. Done in `bc0c32fb`.

## 2. Docs and close

- [ ] 2.1 README "Changing configuration on an existing deployment": it says an interrupted boot is retried
  with the same file, instead of leaving components behind until the revision is raised again; and a newer file also
  removes a retained model registry or service it does not define, so one to keep goes into the file first.
- [ ] 2.2 `task spec:check` and CI green; archive the change after the approving review record.
