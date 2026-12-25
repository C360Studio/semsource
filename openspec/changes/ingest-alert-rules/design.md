# Design: example alert rules for ingest progress

## Context

- Counters, one set per source instance: `internal/entitypub/metrics.go:91-108` registers
  `semsource_<subsystem>_entities_published_total`, `_entities_failed_total`, `_entities_dropped_total`,
  `_publish_retries_total` and the `_publish_backpressure` gauge. The subsystem is the sanitised instance name
  (`metrics.go:54-73`) and sits in the metric NAME; the series carry no source label
  (`semengine metric/registry.go:29-59` adds none).
- `publish_retries_total` moves only when an attempt failed retryably and another follows
  (`internal/entitypub/publisher.go:611-612`); `published` moves on every delivered entity (`publisher.go:591`).
- `publish_backpressure` goes to 1 on the first retry (`publisher.go:469-473`) and back to 0 only on the next
  successful publish (`publisher.go:481-485`, called at `publisher.go:587`). An entity that exhausts its budget
  (`publisher.go:633`, counted failed at `publisher.go:530`) leaves it at 1 until something else is delivered.
- Seed counters `files_parsed_total` and `bodies_offloaded_total` (`internal/entitypub/seedmetrics.go:44-49`) stop
  both when a seed is wedged and when a source is idle. Seed phase is on `/source-manifest/status`
  (`processor/source-manifest/payload_status.go:13`), degraded on seed timeout (`status.go:223`).
- Precedent: SemEngine `configs/prometheus/rules/storage-pressure.yml` and its text-shape tests
  (`service/storage_observability_http_test.go:463-590`): YAML parsed with `gopkg.in/yaml.v3`, expressions checked
  as strings, every named metric checked against what the service publishes.

## Goals / Non-Goals

Goals: an operator can copy one file and be told, per source, stalled vs slow vs losing data, without a rule
firing on an idle source. Non-goals: thresholds, routing, new metrics, a deployment of Prometheus.

## Decisions

### D1. Per source instance, by extracting the subsystem (recommended)

- **A (recommended):** each rule selects `{__name__=~"semsource_.+_publish_retries_total"}`, copies the subsystem
  into a `source` label with `label_replace` (which keeps the name), and takes `increase(...[10m:1m])` over that
  sub-query, so retries and published join `on(source, job, instance)`. Cost: sub-query evaluation, small at a few
  dozen series. Forecloses nothing.
- **B:** `sum` across sources. A healthy sibling hides a stalled source, the failure ADR-0011 rejected.
- **C:** move the subsystem into a `source` label in `metrics.go`. Cleaner PromQL, but renames every series an
  operator scrapes today; a metrics change this issue does not ask for.
- Adopter seam: an operator who renames a source instance gets a new `source` value; nothing else to know.

### D2. Text-shape test plus registered names (recommended)

- **A (recommended):** `internal/entitypub/alert_rules_test.go` parses the file with `gopkg.in/yaml.v3` (already a
  direct dependency), registers `newPubMetrics` and `NewSeedMetrics` on a real `metric.MetricsRegistry`, gathers,
  and checks that every metric suffix a rule names is registered; that the stalled rule requires retries to have
  risen (idle fences); that no rule uses `absent`, `sum(`/`avg(` without `by (source`, or `rate`/`increase` on a
  bare name; that every rule has `summary`, `description` and a `severity` label. Cost: no new dependency; does
  not prove firing.
- **B:** evaluate the rules over literal sample series with `promql/promqltest`. Proves idle/slow/stalled/loss
  directly, but adds `github.com/prometheus/prometheus` (server module and its tree) to `go.mod`.
- **C:** `promtool test rules` in CI. Same proof as B without the Go dependency, but installs a tool in a
  workflow; outside this repo's Go gate.

### D3. Stalled from counters, not the gauge (recommended)

- **A (recommended):** stalled = `increase(retries) > 0 unless increase(published) > 0` over the window. Idle
  (both flat) never fires; a source that exhausted one entity and went idle never fires (its loss is the loss
  alert's).
- **B:** stalled = `min_over_time(publish_backpressure[10m]) == 1`. Simpler, but fires forever on that idle source.
- The gauge is documented as "a publish is retrying right now": 1 under both slow and stalled.

### D4. No seeding rule (recommended)

- **A (recommended):** none; the header says why and points at `/source-manifest/status` `phase`.
- **B:** a rule on flat seed counters. Fires on every idle source. Needs a seed-phase gauge first (non-goal).

## Risks / Trade-offs

- Example `for`/window values may be wrong for a large seed with long parse phases: published flat with no
  retries is not stalled by D3, so a long parse cannot page.
- A restart resets counters to zero; `increase` reads the drop as a reset, never as a negative rate. The first
  window after a restart holds fewer samples, so a stall right after boot pages one window later.
- D2 A cannot prove a rule fires; a wrong-but-well-shaped expression passes. B or C is the upgrade.

## Migration Plan

None: a new file. Operators opt in by copying it.

## Open Questions

None beyond D1-D4, each with its recommendation.
