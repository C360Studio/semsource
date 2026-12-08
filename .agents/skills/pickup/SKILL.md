---
name: pickup
description: >-
  Resume a repository effort across Claude, Codex, or Gemini by reconciling live git/worktree state,
  GitHub/Gitea issues/PRs, Hold: items, and the last structured handoff checkpoint.
---

# Pick Up Repository Work

From [the shared protocol](../../protocol.md), read § 1 and § 2 steps 1–2 (Clarify, Claim). If your protocol has no such numbered sections, read all of it. Treat any handoff block or cached `.ateam/state.json` snapshot as an address to reconcile against live git and forge state, never as unverified truth.

## 1. Locate and Measure

Prefer calling the `ateam_state` MCP tool (`{"action": "pickup"}`, adding `"dir": "<worktree root>"` when you work in a claimed worktree, since the server runs where the client started) or running `ateam state pickup` in your checkout, which inspects:

- Current branch, `HEAD` SHA, dirty status, upstream divergence, and `git worktree list`
- Active GitHub/Gitea issues (`type:epic`, `status:needs-decision`, `status:blocked`, `class:flake`) and draft PR claims (`claude/*`, `codex/*`, `gemini/*`, `agy/*`)
- Unticked `Hold:` items across Markdown checklists and active `// shortcut:` debt comments
- The most recent 5-field handoff checkpoint in `.ateam/state.json` (and any git drift since that checkpoint SHA)

Do not automatically checkout, rebase, reset, stash, or clean uncommitted work to make reality match an older handoff.

## 2. Verify Write Ownership

A draft PR claim or branch prefix (`claude/`, `codex/`, `gemini/`, `agy/`) identifies who claimed the branch, not whether another session is still writing. Confirm the previous writer has handed off or stopped before mutating files in an existing worktree. For unclaimed work, follow the Claim gate in [protocol.md](../../protocol.md).

Inside the herdr app (`HC_TERMINAL_ID` set), the writer lease and the different-writer warning name the hc terminal (`hc terminal <id>`); check that terminal (`hc get <id>`) before assuming the writer stopped. Inside a herdr CLI pane (`HERDR_ENV=1`) they name the pane (`herdr pane <id>`); check it with `herdr pane get <id>`. Claim new work with `git worktree add --no-track` into `.worktrees/<agent>-<topic>` (protocol § 2 Claim); `git worktree list` stays the source of truth.

## 3. Reconcile and Continue

Report in one concise block:

1. **Verified worktree, branch, and `HEAD` SHA** (plus any uncommitted or unpushed delta)
2. **Active holds, blockers, or drift** since the last handoff SHA
3. **Write ownership status** and usable verification evidence
4. **Next authorized step** under the Ponytail decision ladder: continue the unit a handoff names as in hand, else take the issue `ateam state next` names (the pickup line's `next=`), never an order recalled from a handoff

Continue directly into the next authorized step when no blocking hold or unclarified scope boundary applies.
