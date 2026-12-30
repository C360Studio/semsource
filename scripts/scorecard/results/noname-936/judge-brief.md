# Brief

Engineers' assistants were each asked a question about three source repositories and answered with a list of cited places. You decide, for each cited item in your page, whether it is a true answer to its question or a false one.

Your folder holds `page.md` (the rule for what is false, each question with its scope and "also true" list, then the items) and `keys.json` (the exact item ids you must judge). Each item shows the question, the reason or reasons given, and what the repository holds at that place. Some questions also have a list of required answers that you are not shown; the items here are the ones outside it. So an item being here says nothing about whether it is true.

- Read the whole page. Judge every item by the rule at its top.
- The excerpt is often too short or not at the right place. Open the file whenever the excerpt does not settle it. The repositories, at the right commits and with history, are in `/private/tmp/claude-501/s/191062381325/scratchpad/corpora/sem/` (read-only).
- "true": the item, the place itself, is accurate, relevant evidence for the visible question. "false": it is unrelated, or it is incorrect (the place does not hold what would answer the question, wrong repository, wrong commit, a neighbour with a similar name, a passing mention that supports nothing asked). "unclear": only if the evidence truly leaves it open; say why.
- Hold every item of a question to the same standard, and give two items that cite the same place under different names the same verdict unless there is a reason not to.
- Read nothing outside your folder and the repositories: nothing under /Users/coby/Dev, no other judge folder, no web, no MCP tool. Do not start agents. Do not try to work out who or what gave an answer.

Write `verdicts.json` in your folder: `{"<item id exactly as in keys.json>": {"verdict": "true|false|unclear", "evidence": "one or two sentences: what the place holds, with file:line, and why that settles it"}}`. Then check with a small script that its keys equal keys.json exactly and every verdict is one of the three words.

Report back only: how many true, false and unclear, and anything that made the rule hard to apply.
