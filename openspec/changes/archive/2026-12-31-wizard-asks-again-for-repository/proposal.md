# The git and repo wizards ask again for a repository they cannot use

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:3536fc938ac2

Track: quick (modifies one `runtime-configuration` Requirement; no new Requirement, one capability, no gate file).

## Why

Reproduced on main at 66cc5531 with tests that drive `semsource init` and `semsource add` (#498):

- The git wizard writes `git.example.com/acme/widgets` as a local path under the working directory and reports
  success. A directory whose path holds `@` is refused as a bad URL.
- The repo wizard checks nothing at the prompt. `init` refuses the URL after the last question and discards every
  answer. The wizard also cannot take a local path, although `semsource add repo --path` can.

The current spec says a refused URL typed into a wizard makes `init` fail. #498 asks for a chance to retype it, so that
scenario has to change.

## What Changes

- Both wizards ask "Repository path or URL" through one shared prompt. A URL that `config.ValidateGitURL` accepts is
  written as `url`. An existing directory is written as an absolute `path`. Anything else gets that validator's message,
  which names the accepted forms, and the question again.
- If input ends after a refusal, the command fails with that message and writes nothing.
- The scenario about `init` and refused URLs says this, and two scenarios cover the wizards. The Requirement's body and
  its other scenarios are unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The wizards refuse a directory that does not exist (recommended).** A mistyped path is caught at once. Someone
  registering a directory they have not created yet uses `semsource add git --path` or `add repo --path`, which still
  accept it. Alternative: ask "use it anyway?", one more question for a rare case.

## Non-goals

- The flags of `semsource add`, `init --quick`, and the rules in `config.ValidateGitURL`.
- Checking that a directory is a git repository, or that a remote can be reached.
- Expanding `~`: today it is written literally under the working directory; it will be refused as not existing.
