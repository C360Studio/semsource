# One rule for source readiness on status, capabilities and health

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:e26b3fa17a3c

Track: design (adds two `ingestion-readiness` Requirements and modifies one in `source-workbench`; no gate file).

## Why

Reproduced on main at 3750fb1f by feeding source reports through the real aggregation (#452). One file that is skipped
because it does not parse leaves status at `ready`, on purpose: its error count never falls. From the same report,
capabilities calls the sources degraded and hides the source list from the workbench, and health says unhealthy, until
restart. The source list is also hidden while sources seed, although it is configuration. The spec asks for this today.

The phase alone would hide real failures. A failing git or s3 poll does not change it, and a failing url fetch
sets only the count. The count has to go, so those failures need `last_error`.

## What Changes

- Source readiness in capabilities, and `healthy` in health, follow the aggregate phase. A source with a `last_error`
  is flagged beside it, in the source reason and in health's `Sources` row. An error count alone flags nothing.
- A url source reports `last_error` while none of its pages can be fetched, and clears it when one can. The text names
  the host and a fixed cause or HTTP status, never the URL or the raw error. Its error count includes the pages
  failing now and falls when they recover.
- The source list is always advertised as ready. The workbench's Sources card shows the reason, one line.
- QUICKSTART's row on `error_count` says what a count without a `last_error` means.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A failed poll does not make the service unhealthy (recommended).** Health stays `healthy: true` with its `Sources`
  row unhealthy, and capabilities stays ready with a reason. A reader of only the top-level `healthy` no longer sees it.
- **Only the source list is served whatever the state (recommended).** The project summary and the predicate list
  still wait for the sources, as today.
- **A url source is flagged only when all its pages fail (recommended).** One dead page among working ones would
  otherwise flag the source until someone removes it, the fault this issue is about. The price: that page shows only
  in status's error count and as a warning in the log at each poll. Showing both needs a status field per page.

## What stays unreported in capabilities and health

- Skipped files: code, docs, config and media that cannot be read or parsed. Status counts some; the log names them.
- One dead page of a url source while another page can be fetched.
- Code, unwatched docs and config sources retry a missing path for about four minutes without a `last_error`. The phase
  is `seeding`, then `degraded` at the seed timeout, never `ready`. The error appears once the retries run out.

So no `last_error` does not mean nothing was skipped. Entities lost on the way to the graph still degrade the phase.

## Non-goals

- The aggregate phase, the seed timeout, and what other sources count or put in `last_error`.
- The url source's log lines, which already print the configured URL. Workbench polling and refresh is #475.
- An s3 source with watching off never reaches `ready` (#957).

Consumers: the workbench reads capabilities. Who reads the health envelope outside this repository is not verified.
