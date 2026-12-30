# Run plan: questions with no name to search for (#936)

Fixed before any session. Questions, scopes and key: [`agent/noname.json`](../../agent/noname.json). Nothing here, in the
questions or in the key changes after the first measured session.

## The marks, copied from the issue

Medians over the three passes, summed over the 12 questions.

- **Pass, all of:** A finds at least 95% of the entries B finds; A has no more false items than B; A spends at most 0.7 times B's tool-result bytes and 0.7 times its list price.
- **Stop, any of:** A's list price is at least B's; A finds under 90% of what B finds; A has more than 1.5 times B's false items.
- **Between:** no product claim follows.

The marks do not change after the first measured session. An incomplete run gives no verdict and returns to the owner.

## How the marks are calculated

`agent/noname.py verdict` does this, and `agent/test_noname.py` tests it on numbers worked out by hand.

- **Per session:** *found* is the number of key entries earned. *False items* is the number of distinct listed items judged
  false. *Bytes* is what the tools returned. *List price* is Claude Code's `total_cost_usd`.
- **Medians:** for each measure, arm and question, take the median of the three passes. Then add up the 12 medians. The marks
  compare those sums, A against B, with no rounding. There is no second way of adding up.
- **"95% of what B finds"** compares counts. It does not ask for the same entries.
- **Also reported, never used for the verdict:** each pass's own total, and lists wrongly called complete.
- **If B has no false items,** the marks are applied as written. A sum of 0 for A meets the pass mark. Any sum of 1 or more
  fails it and is a stop, because 1 is more than 1.5 times 0. One false item in one pass of three leaves that question's
  median at 0. If this stop alone decides the verdict, the summary says so.
- **A pass and a stop cannot both hold.** Everything else is "between".

## Grading with the existing tools

`agent/noname.py` puts the new set where `grade.py`, `run.py` and `judge.py` read their questions. Those files,
`inventory-grade.jq` and every existing set, key and mark stay as they are.

- **`grade.py`** credits an item only by its own repository and file: code by its symbol or a line in its span, a document by
  its heading or a line in its range, a dependency by name and version, a commit by its ID. Its v1 marks cover other sets and
  print nothing for this one.
- **`judge.py`** writes every item outside the key to one page, with what the corpus holds there. Its "what calls X?" script
  covers three old questions only, so every item here is read.
- **`noname.py check`** confirms that each entry stands at the pins and that the unchanged grader credits it, both to an answer
  that names it and to one that gives only its line. With `--leads` it also lists the words and word pairs of each question that
  ten files or fewer hold, a key file among them.

## Judging false items without knowing the arm

1. After all 72 sessions, `grade.py` runs once with its output discarded, so nobody sees a score by arm. It merges the items
   outside the key over both arms and all passes, sorted by name and without the arm. An item both arms list gets one verdict.
2. `noname.py judge` adds the rule in step 4, each question's scope and its "also true" list, and replaces tool names in the agents'
   reasons with `[tool]`. `grade.py` keeps only the last session's reason for a merged item, so `noname.py` puts back every reason
   given, side by side and sorted by their text. If the sessions cite different lines, the page shows the place by its name.
3. Two fresh agents judge every item, apart from each other, from that page and the corpus. They are not told that there are
   arms. A third settles each disagreement and each "unclear" as true or false.
4. What counts as false: "Accept accurate, relevant supporting evidence, including also_true and equivalent unlisted evidence.
   Scope exclusions remove requirements. Do not penalize an accurate answer to the visible question for a hidden exclusion. Count
   unrelated or incorrect items as false." The cited item is judged, not the prose about it.
5. The verdicts are committed before anyone runs `noname.py verdict`. They do not change afterwards.

The page can still hint at the arm through an item's wording. The judges are also Claude models, as the sessions are.

## The sessions

- **Arms.** A: SemSource's seven read tools, runner arm `t0`. B: a shell with `rg`, `git` and `gopls`, runner arm `base`.
- **Both arms:** model `claude-opus-5-5`, effort `medium`, `run.py`'s own setting and the one #818 used. The prompt and answer
  shape are the same but for the line naming the tools. One fixed Claude Code binary, passed with `--claude`, serves every
  session, so an update cannot land between them.
- **Machine:** the mini. The Tier 0 stack and B's container both stay up from the first session to the last, so each arm runs
  beside the same load. No other heavy work runs. Sessions start only once the stack is ready and `gopls` is loaded.
- **Order:** 12 invocations of `run.py`, one at a time, each asking 6 questions with 2 sessions at once. Each group of 6 is
  asked of both arms back to back. Which arm goes first alternates by pass and by group, so each goes first three times:

  | Pass | N01 to N06 | N07 to N12 |
  | --- | --- | --- |
  | 1 | A, B | B, A |
  | 2 | B, A | A, B |
  | 3 | A, B | B, A |

- **Caches:** the arms have different tools and prompts, so neither reads the other's prompt cache. Groups are the same size
  and spacing in both arms, so each writes and reads its own cache alike. SemSource and `gopls` both stay warm.
- **Between B's groups** the sessions' own folders in the container are deleted, because the runner reuses their user IDs.

## Spend and stops

- **At most $90 at list price** for the measured and trial sessions together. The agents that judge false items run in
  the developer's session: they are not part of the $90, and the summary reports them separately (coordinator,
  2026-12-30). Every invocation gets `--cap 82` and the same `--runs-dir`. #818's sem\* sessions cost $0.31 and $0.43 on
  average, which would make 72 sessions about $27. These questions may cost more.
- **Trial:** one session per arm on the existing question I02, to prove the setup. It counts towards the cap. Use the
  original `run.py` for I02. Move each trial record and transcript to `<runs-dir>/trial/<arm>/`, preserving the shared
  ledger. None of the 12 questions is tried.
- **A session that ends by itself without an answer,** or at its own $2.50 budget, is a result: nothing found, no false items,
  and its bytes and price count. It is not repeated.
- **A session that fails** (a connection error, a crash) is asked again in the same place before the next group starts. Its
  transcript is kept and its price counts towards the cap, not towards the marks. After three failures of the same session,
  the run stops as blocked.
- **A void session** (wrong tools, model or server) stops the run. The cause is fixed before that session is asked again.
- **After an interruption,** each session that has a transcript but neither a record nor a ledger line gets a ledger line of
  $2.50 by hand before anything restarts, since the runner loses them (#827). `noname.py all` refuses to resume until then.
- **If the cap, a usage limit or overage stops it,** the work is handed off as blocked. Fewer than 72 sessions gives no verdict.
- **Under 11 GiB of free disk,** no new group starts.

## The stack

One Tier 0 stack from an image built from `main` when stage 2 starts, its commit recorded. It uses
[`rel-v1/rel.json`](../rel-v1/rel.json) on the trees that `agent/corpus.sh sem` builds, which B's container mounts too. Those
trees hold no commit later than the pins, so neither arm can reach this key. After the run, only what it created is removed.

## Who wrote the questions

One fresh agent wrote the questions, scopes and key from the pinned files. It was told not to read other checkouts,
earlier question sets or replies, and not to use SemSource. It was told that something is being compared, but not what.
It ran no code from the corpus. A separate model, a Codex run, checked the key against the same files and asked for
changes, which the developer applied after checking each one
([check](https://github.com/C360Studio/semsource/pull/937#issuecomment-8231597587)). No session starts before the
coordinator says the key passed.

## Accepted limits

- Masking tool names does not hide every trace of the arm.
- Over three passes, one arm goes first twice and the other once within each group of six.
- Nothing guarantees that both arms hit the prompt cache equally often.
