# A runtime removal of a discovered submodule follows it across pin moves

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:d666f198d492

Track: design (adds a `source-discovery` Requirement, changes another, and changes the boot reconcile path in `cmd/semsource/discovery.go`).

## Why

#305: a runtime removal of a discovered component is a disabled envelope, and boot reconcile never re-enables one
(owner ruling Q1 on #300). A submodule's three component names (ast, docs, config) carry its 12-hex gitlink SHA, so
when the parent repository moves the pin, the next boot builds new names and puts them enabled: the submodule the
operator removed is ingested again, with no warning. The old-SHA disabled envelope also stays forever, one set per
bump. A pin bump is a routine commit in the parent, and removing a discovered submodule usually means "do not index
this dependency", so a real operator hits this. The only other off switch, `"submodules": false`, turns off every
submodule of the repository.

Owner answer (passed on by t167, recorded on PR #913, comment 8149771467): option A — follow the removal across pin
moves; under the new pin keep disabled each kind the operator disabled, delete the old-SHA disabled envelope in the
same pass, and a moved pin whose kinds are all disabled must not show as `restart_required`.

## What Changes

- **Boot carries a removal to the moved pin.** For a submodule link (parent source and submodule checkout path), when
  the previous boot's record names a disabled component of one kind (ast, docs or config) that this boot no longer
  builds, and this boot builds a component of the same kind over the same checkout path, the new component is put
  disabled and the old disabled envelope is deleted in the same pass.
- **An unpopulated link keeps its removals, nested links included.** While a gitlink exists but its tree is empty
  (a plain clone before `git submodule update --init --recursive`), boot keeps the recorded disabled components
  rooted at or beneath it in place and recorded, so a nested submodule the empty tree hides keeps its removals too;
  once the tree is populated, the carry above applies at each link's own path (judge rounds 1 and 2).
- **The runtime check stays quiet for a fully removed link.** A submodule whose three kinds are all disabled after
  boot reconcile is not reported pending when its pin moves, its tree is populated, or the link goes away, so it
  never sets `restart_required`. A link with some kinds still enabled reports as today.
- Entity IDs, instance names, the manifest record format and the branch path are unchanged.

## Non-goals

- A way to re-enable a removed discovered component. None exists today for a discovered name (it has no file or
  runtime add of its own); this change keeps that as it is, and a moved pin no longer re-enables it by accident.
- Following a removal when the submodule's checkout path changes (a moved or renamed link): that is a new link.
- Cleaning up the disabled envelopes of a link that is gone entirely; they stay, as today.

Consumers: operators of SemSource; no sem* product contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A removal belongs to the link and the kind (design D1).** Removing only a submodule's docs component keeps only
  its docs off after a bump; its code and config keep being ingested at the new pin.
- **The link is matched by the component's checkout path from its stored config, not by name text (D2).** Two
  parents linking one submodule at different paths keep separate removals. A link whose path changes is new and is
  admitted enabled.
- **A fully removed link reports nothing pending (D3).** Neither a moved pin, a newly populated tree nor a removed
  link appears under `discovery.pending`, since a restart starts nothing for it. A partly removed link still reports.
- **Only disabled names are held while a link is unpopulated (D2).** An enabled component of an emptied link still
  retires at that boot, as today, and comes back enabled once the tree is populated.
