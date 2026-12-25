## ADDED Requirements

### Requirement: SemSource ships example alert rules for ingest progress

The repository SHALL ship a report-only Prometheus rule file, `configs/prometheus/rules/ingest-progress.yml`, that
evaluates the publish counters per source instance and separates stalled (retries rising, nothing published), slow
(retries rising, still publishing) and losing data (failed or dropped rising). Every metric a rule names SHALL be one
SemSource registers.

#### Scenario: An idle source does not page

- **GIVEN** a source in its watch phase with nothing to publish, so its published, failed, dropped and retry
  counters are all flat over the evaluation window
- **THEN** no rule in the file fires for it

#### Scenario: A stalled source is named

- **GIVEN** two sources on one scrape target, one whose retries rise while its published count is measured flat
  over the same window, and one publishing normally
- **THEN** the stalled rule fires for the first source only, with the source named in a label

#### Scenario: Slow is distinct from stalled

- **GIVEN** a source whose retries and published count both rise
- **THEN** the slow rule may fire for it and the stalled rule does not

#### Scenario: Data loss is flagged

- **GIVEN** a source whose failed or dropped count rises, including a terminal error on the first attempt that
  counts failed while its retries and published counts stay flat
- **THEN** the data-loss rule fires for that source, whatever its retries and published counts do

#### Scenario: A source that gave up and went idle does not read as stalled

- **GIVEN** a source that exhausted its retries on one entity, counted it failed, and then had nothing to publish
- **THEN** its earlier retries may count toward the stalled rule until they leave the window, and once its retry
  increase is zero the stalled rule does not fire for it, even though its backpressure flag stays raised

#### Scenario: The rules name only registered metrics

- **WHEN** the rule file is checked against the metrics SemSource registers for a source instance
- **THEN** every metric a rule names is one of the four publish counters registered for it, and no rule alerts on
  a series disappearing

#### Scenario: The rules are annotated examples with their semantics beside them

- **WHEN** an operator opens the rule file
- **THEN** every rule carries a `severity` label and `summary` and `description` annotations, and the file states
  that thresholds, windows and routing are the operator's, that idle is not stalled, that series are per source
  instance, that an observed decrease is treated as a reset, and that backpressure stays set from a retry until a
  successful publish, so the gauge alone cannot sustain a stall alert
