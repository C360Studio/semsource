---
name: orchestration-check
description: >-
  Decide whether logic belongs in a rule, in a pkg/lifecycle workflow, or in a component. Use when adding
  orchestration logic, designing a multi-step process, or reviewing a change that moves work or state between them.
---

# Orchestration check

Start from the logic the user names. SemEngine has no separate workflow engine: rules start work, components do it,
and `pkg/lifecycle` keeps the declared phase of a named entity. Each owns its own state and nobody else's.

## The three parts

| Part | Does | Owns | Does not own |
| --- | --- | --- | --- |
| **Rule** (`processor/rule`) | Notices a state, fires a bounded list of actions | Conditions, actions, its match record, firing caps | The work itself, or judging content |
| **Lifecycle** (`pkg/lifecycle`) | Keeps a named entity's phase to its declared transitions | Phases, the transitions table, which fields an operator or rule may write | The work, or any private store of its own |
| **Component** | Does one unit of work | How the work runs, its own working state, its output | Which workflow called it, or why |

## Quick decision

| Pattern | Use |
| --- | --- |
| When X holds, do Y once | One rule |
| A, then B, then A again, a bounded number of times, over a named entity | Rules over a lifecycle workflow |
| Call a model, run a tool, write files | A component |

## Five rules

1. **Rules start work; they do not do it.** A rule fires bounded actions, not business logic. Anti-pattern: rule A
   sets `step=1`, rule B watches for `step=1` and sets `step=2`. Fix: keep durable progress as the phase of a
   lifecycle entity, and let rules start components.
2. **Lifecycle keeps the phase; it does not do the work.** It checks a transition against the declared table.
   Anti-pattern: processing hidden in a `lifecycle_transition`. Fix: move the processing into a component and
   transition only declared entity state.
3. **Components do not know their caller.** Anti-pattern: a component checks a workflow ID to decide what to do. Fix:
   pass the difference as configuration, not as who called.
4. **Each piece of state has one owner.**

   | State | Owner |
   | --- | --- |
   | When to fire | The rule's conditions |
   | Match record, entry count, each action's attempt count | The rule processor, in `RULE_STATE` |
   | Phase and progress of a named entity | The entity in `ENTITY_STATES`, through `pkg/lifecycle` |
   | Working state of a run (pending calls, loop position) | The component |
   | Domain entities | `ENTITY_STATES`, written by graph-ingest |

5. **Progress an operator should see is modelled.** A simple hand-off is a rule; durable multi-step progress is a
   lifecycle workflow. An attempt, outcome or guard value is execution state, never a phase
   ([ADR-111](../../../docs/adr/111-durable-execution-primitive.md), Decision 1).

## Where state is stored

| Kind | Storage | In the graph? |
| --- | --- | --- |
| Domain and lifecycle entities | `ENTITY_STATES` | Yes |
| A component's working artifacts | Its own bucket or object store | No; the graph holds a triple with the key |
| Events and work items | JetStream streams | No |

Rules carry references, never bulky content: the content lives in a durable store, and a judgement about it is made
by a component that writes the result as structured facts. Do not write opaque working artifacts to `ENTITY_STATES`;
they pollute the graph. A lifecycle phase, parent and child references, an audit source and progress an operator
should see are graph facts when they describe a named entity. The rule processor reads entities only from
`ENTITY_STATES` and messages only from its inputs; it cannot read a component's own bucket
([entity-or-bucket](../entity-or-bucket/SKILL.md), "Who reacts to the fact").

## Example: a review loop with a limit

Rules over a `review` workflow whose phases include `ready`, `needs_fix`, `completed` and `failed`, with edges from
`ready` to `completed` and from `needs_fix` to `failed`. The review and the fix are components; the rules only start
them and end the loop. A failed review moves the entity to `needs_fix`, a fix moves it back to `ready`, and a passing
review moves it to `completed` (for example by a rule on the review's result calling `lifecycle_complete`). The phase
field and `lifecycle_fail` need the rule processor to have a lifecycle manager (`processor/rule/docs/actions.md`,
"Lifecycle actions"):

```json
[
  {"id": "request-review", "type": "expression", "entity": {"pattern": "acme.*.delivery.*.review.*"},
   "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "ready"}],
   "on_enter": [{"id": "review", "type": "publish", "subject": "review.requested", "max_iterations": 4}]},
  {"id": "request-fix", "type": "expression", "entity": {"pattern": "acme.*.delivery.*.review.*"},
   "conditions": [{"field": "$entity.lifecycle.phase", "operator": "eq", "value": "needs_fix"}],
   "on_enter": [{"id": "fix", "type": "publish", "subject": "fix.requested", "max_iterations": 3}]},
  {"id": "fix-limit", "type": "expression", "entity": {"pattern": "acme.*.delivery.*.review.*"},
   "conditions": [{"field": "rule.action.capped", "operator": "array_contains", "value": "request-fix:fix"}],
   "on_enter": [{"type": "lifecycle_fail", "workflow": "review", "reason": "three fixes did not pass review"}]}
]
```

Every cap that can trip has an ending. The loop allows four reviews (the first and one after each of three fixes)
and three fixes. Review 4 runs on the fourth entry into `ready`; if it passes, the entity completes. If it fails, the
fourth entry into `needs_fix` skips the fix request at its cap. With triple writes on, that skip writes
`rule.action.capped` to the entity with the object `<rule ID>:<cap key>`, here `request-fix:fix` because the action's
`id` is its cap key (`processor/rule/docs/state-tracking.md`, "The firing cap"). `fix-limit` matches it and ends the
loop in `failed`, so the review cap is never reached: there is no fifth entry into `ready`.
`TestCapFactFiresSecondRule` (`processor/rule`) runs the same hand-off between a capped rule and the rule that reacts.
Without `max_iterations` on `review`, its default cap of 3 would skip review 4 and leave the entity in `ready` with no
fact any rule reacts to: count every entry each capped action can see. For the questions every such loop answers,
see [loop-supervision](../loop-supervision/SKILL.md).
