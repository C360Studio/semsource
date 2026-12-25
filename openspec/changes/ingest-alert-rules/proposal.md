# Example alert rules tell a stalled source from a slow one

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:c4764f3bdf5a

Track: design (adds one Requirement to `runtime-telemetry`). No Go code outside a test changes; no metric is added,
renamed or relabelled; no boot path, ID or graph change.

## Why

#578: ADR-0011 made three ingest states readable from the publish counters
(`internal/entitypub/metrics.go:17-27`): retries rising with published rising is slow; retries rising with published
flat is stalled; failed or dropped rising is data loss. Nothing evaluates them. No file in the repository declares a
Prometheus `alert:`, so a monitoring backend is never told. SemEngine ships example rules next to its metrics
(`configs/prometheus/rules/storage-pressure.yml`) with a test fencing what they depend on; this does the same.

Consumer: SemTeams' read-only operations investigation pack names slow-versus-stalled ingest as its second drill
case; the drill cannot start until a rule exists here. Detection stays SemSource's.

## What Changes

- New `configs/prometheus/rules/ingest-progress.yml`: three report-only alerts per source instance:
  stalled (retries rising, nothing published), slow (retries rising, still publishing) and losing data (failed or
  dropped rising). Thresholds and `for` windows are examples the operator tunes.
- The file's header states what the rules depend on: idle is not stalled, series are per source instance, what a
  restart does to a rate window, and how `publish_backpressure` relates to the counters.
- A Go test fences those properties: it checks the four publish counters SemSource registers and each rule's
  source extraction, matching and conditions.
- A README line under the metrics port points at the file.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **One alert per stalled source, not one for the whole instance (recommended).** An operator is told which
  source stopped. The source name sits inside the metric name today, so each rule extracts it with a short
  sub-query. Alternative: one instance-wide alert, which a healthy sibling source hides; or moving the source into a
  label, which renames every series operators already scrape.
- **The test checks the rule text and the registered metric names (recommended).** It runs with the unit tests and
  adds no dependency. Alternative: evaluate the rules against sample series with Prometheus's own engine, which
  proves firing directly but adds the whole Prometheus server module to the build.
- **Stalled is read from the counters, not the backpressure flag (recommended).** A source is stalled only when
  its retries rose and its published count was measured flat over the same window; a source with all four
  counters flat is idle and pages nothing. A source that gave up on an entity keeps the flag raised until its next
  delivery, so the flag alone never keeps a stall alert going; a first-attempt failure pages as data loss.
- **No seeding rule (recommended).** The seed counters look the same when a source is wedged as when it has nothing
  to do, so a rule on them would page on every idle source. The status payload's phase answers that question.

## Non-goals

- Thresholds, routing and response: the deployment operator's.
- New metrics, a seed-phase gauge, or renaming series.
- Shipping a Prometheus or Alertmanager deployment, or wiring the rules into the dogfood stack.
