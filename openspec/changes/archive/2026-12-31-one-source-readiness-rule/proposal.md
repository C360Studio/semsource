# One rule for source readiness on status, capabilities and health

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:b4867ecf5775

Track: design (adds three `ingestion-readiness` Requirements and modifies one in `source-workbench`; no gate file).

## Why

Reproduced on main at 3750fb1f by feeding source reports through the real aggregation (#452). One file that is skipped
because it does not parse leaves status at `ready`, on purpose: its error count never falls. From the same report,
capabilities calls the sources degraded and hides the source list from the workbench, and health says unhealthy, until
restart. The source list is also hidden while sources seed, although it is configuration. The spec asks for this today.

The phase alone would hide real failures. A failing git or s3 poll does not change it, and a failing url fetch
sets only the count; so does a code source whose folder is gone. The count has to go, so those need `last_error`.

## What Changes

- Source readiness in capabilities, and `healthy` in health, follow the aggregate phase. A source with a `last_error`
  is flagged beside it, in the source reason and in health's `Sources` row. An error count alone flags nothing.
- A url source reports `last_error` while none of its pages can be fetched, and clears it when one can. The text names
  the host and a fixed cause or HTTP status, never the URL or the raw error. Its error count includes the pages
  failing now and falls when they recover.
- A code source reports `last_error` while the periodic reindex of one of its folders fails, for example because the
  folder was deleted or moved, and clears it after a pass without a failure. The text is the folder and a fixed cause.
- The source list is always advertised as ready. The workbench's Sources card shows the reason. QUICKSTART follows.
- Consumers: the workbench reads capabilities. Who reads the health envelope outside this repository is not verified.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A failed poll does not make the service unhealthy (recommended).** Health stays `healthy: true` with its `Sources`
  row unhealthy, and capabilities stays ready with a reason. A reader of only the top-level `healthy` no longer sees it.
- **Only the source list is served whatever the state (recommended).** The project summary and the predicate list
  still wait for the sources, as today.
- **A url source is flagged only when all its pages fail (recommended).** One dead page among working ones would
  otherwise flag the source until someone removes it, the fault this issue is about. The price: that page shows only
  in status's error count and as a warning in the log at each poll. Showing both needs a status field per page.
- **A code source that lost a folder is flagged (recommended).** Today its error count warns; without this it would read
  as healthy. Alternative: list it below and file a follow-up; until then that failure is silent.

## What stays unreported in capabilities and health

These cases do not set a current source error (see design, Context). Some raise the error count. S3 records unreadable objects separately in its skip totals, and a missing path during seed retries can leave the error count at zero.

- Code, docs, config and media: a file that cannot be read or parsed. One bad file must not flag a source.
- Any type: one item whose ID is too long or whose entity cannot be built. It is refused for good; the log names it.
- Url: one dead page while another can be fetched. Decided above.
- Code, config and unwatched docs: a missing path during the first four minutes or so, while the seed retries. The phase
  is not `ready` then: `seeding`, and for a source configured at boot `degraded` at the seed timeout.

Nothing reports these today either, not even the count: a config or media folder that disappears, and a code folder
whose unmounted disk leaves an empty directory. Lost entities still degrade the phase.

## Non-goals

- The aggregate phase, the seed timeout, and what source types other than url and code put in `last_error`.
- The url source's log lines, which already print the configured URL. Workbench polling and refresh is #475.
- An s3 source with watching off never reaches `ready` (#957).
