# A runtime removal of a discovered submodule follows it across pin moves

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:b55917ff412c

Track: design (adds `source-discovery` Requirements, changes another, and changes the boot reconcile path in `cmd/semsource/discovery.go`).

## Why

#305: a runtime removal of a discovered component is a disabled envelope, and boot reconcile never re-enables one
(owner ruling Q1 on #300). A submodule's three component names (ast, docs, config) carry its 12-hex gitlink SHA, so
when the parent moves the pin, the next boot builds new names and puts them enabled: the removed submodule is
ingested again, with no warning, and the old-SHA disabled envelope stays forever. A pin bump is a routine commit,
and the only other off switch, `"submodules": false`, turns off every submodule of the repository.

Owner answer (PR #913, comment 8149771467): option A. Follow the removal across pin moves; under the new pin keep
disabled each kind the operator disabled, delete the old-SHA disabled envelope in the same pass, and a moved pin
whose kinds are all disabled must not show as `restart_required`. Review round 1 answer (comment 8153080708): A.
When parents share an instance name, enabled wins and boot warns; the unique slug that would end the sharing is #914.

## What Changes

- **Boot carries a removal to the moved pin.** For a submodule link (parent source and submodule checkout path), when
  the previous boot's record names a disabled component of one kind (ast, docs or config) that this boot no longer
  builds, and this boot builds a component of the same kind over the same checkout path, the new component is put
  disabled and the old disabled envelope is deleted in the same pass.
- **An unpopulated link keeps its removals, nested links included.** While a gitlink exists but its tree is empty
  (a plain clone before `git submodule update --init --recursive`), boot keeps the recorded disabled components
  rooted at or beneath it in place and recorded; once the tree is populated, the carry applies at each link's path.
- **A shared name stays enabled unless every parent removed it.** Two `path` sources with the same folder name
  (`/work/upstream/app`, `/work/fork/app`) build one instance name for a submodule at one pin. A removal is carried
  to it only when every parent building it carries one; otherwise it stays enabled, the other parent's links are
  untouched, and boot logs a warning naming the parents and the name.
- **The runtime check stays quiet for a fully removed link.** A submodule whose three kinds are all disabled after
  reconcile is not reported pending when its pin moves, its tree is populated, or the link goes away.
- Entity IDs, instance names, the manifest record format and the branch path are unchanged.

## Non-goals

- A way to re-enable a removed discovered component (none exists today); a moved pin no longer re-enables one.
- Following a removal when the submodule's checkout path changes (a moved or renamed link): that is a new link.
- Cleaning up the disabled envelopes of a link that is gone entirely; they stay, as today.
- Ending instance-name sharing between same-named parents: #914 (a unique parent slug).

Consumers: operators of SemSource; no sem* product contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A removal belongs to the link and the kind (design D1).** Removing only a submodule's docs component keeps only
  its docs off after a bump; its code and config keep being ingested at the new pin.
- **The link is matched by each parent's own checkout path, not by name text (D2).** Two parents linking one
  submodule at different paths keep separate removals. A link whose path changes is new and is admitted enabled.
- **A fully removed link reports nothing pending (D3).** A partly removed link still reports.
- **Only disabled names are held while a link is unpopulated (D2).** An enabled component of an emptied link still
  retires, and comes back enabled once the tree is populated.
- **Enabled wins for a shared name (D4).** In the same-folder-name layout a fork's removal is not kept while
  upstream builds the same name; both ingest identical entities, so nothing is lost; boot warns.
