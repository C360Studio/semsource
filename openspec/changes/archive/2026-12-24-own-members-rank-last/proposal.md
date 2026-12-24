# code_impact lists a type's outside dependents before its own methods

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:f5e93b91a4f1

Track: quick. One Requirement of one capability (`fusion-gateway`) changes its order; no Requirement is added, and no
exported surface, boot path or durability behavior changes.

## Why

#848: on osh-core (Tier 0, PR #846's stack), OR01 fell from 5/5 on beta.19 to 3/5. `code_impact
"AbstractSensorModule"` now reports 37 dependents, against 2. Most are the class's own methods under `receiver_of`,
and they fill the first page of 25, so SWEVirtualSensor and SensorSystem, its real subclasses, fall past it.

Cause, confirmed: #806 (#804, merged after beta.19) let Java and Python sources join Go for `receiver_of`,
`parameter_of` and `returned_by` (`processor/code-context/signature_filter.go`, `bindsSignatures`). That is the
spec'd behavior ("Java and Python types list their methods and signature users"). The order is what hurts: entries
sort by repository, path and line after the production split, and a class's methods share its own path, so they
crowd out dependents in other files. A test on main (a Java `Base` with three methods and a subclass `Sub` in
another file, page of 2) returns `[receiver_of:a receiver_of:b]` with no `Sub`.

## What Changes

- Within the production group and within the test group, a seed's own members come after its other dependents. An
  own member is a source with a `receiver_of` edge to the seed; all of its entries move, so `J copy(J j)` listed
  under `parameter_of` and `returned_by` as well moves too. The order inside each part is unchanged (repository,
  path, line, role, handle).
- Own members stay listed, counted in `total` and reachable by paging; every `receiver_of` scenario holds as written.
- One rule for every language that lists `receiver_of` (Go, Java, Python): a Go struct with many methods has the
  same problem.
- No parser, ID or graph change; no reseed. Applies on the next `code_impact` call after deploy.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Rank own members last; do not drop them (recommended).** The agent's first page shows who outside the type
  depends on it; the methods remain on later pages and in `total`. Alternative: drop `receiver_of` from the
  dependents list, which rewrites five spec'd scenarios and loses "what in this type uses the type" answers.
- **Production stays the first split (recommended).** A type's own production methods still come before an outside
  test dependent. Alternative: all outside dependents (tests included) first, which puts test files ahead of the
  type's real code.
- **Every language with `receiver_of`, not Java only (recommended).** Alternative: Java only, which leaves Go and
  Python types with many methods showing the same crowding.

## Non-goals

- Changing `total`, the impact closure count, or the roles themselves.
- Ranking by any other relevance signal (other repository first, subclass before referrer).
