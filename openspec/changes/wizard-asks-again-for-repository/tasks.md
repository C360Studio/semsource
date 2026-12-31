# The git and repo wizards ask again for a repository they cannot use — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Wizards

- [ ] 1.1 Tests through `Init` and `Add` for both wizards: schemeless remote, refused scheme, missing directory, a
  directory holding `@`, and input ending after a refusal. They fail on main.
- [ ] 1.2 One shared prompt used by `cli/wizard_git.go` and `cli/wizard_repo.go`.
- [ ] 1.3 Update the existing tests that expect the first refusal to end the wizard.

## 2. Archive

- [ ] 2.1 Archive the change after the approving review record.
