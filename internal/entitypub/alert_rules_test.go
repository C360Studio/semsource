package entitypub

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/c360studio/semengine/metric"
)

// The example rule file ships next to the counters it reads (#578). These tests
// fence what its rules depend on; they check the text, not firing behaviour
// (no Prometheus engine runs here, design D2).

const alertRulesPath = "../../configs/prometheus/rules/ingest-progress.yml"

type alertRule struct {
	Alert       string            `yaml:"alert"`
	Expr        string            `yaml:"expr"`
	For         string            `yaml:"for"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
}

// The four publish counters the rules may read, written from the requirement
// rather than read from metrics.go.
var alertCounters = []string{
	"entities_published_total",
	"entities_failed_total",
	"entities_dropped_total",
	"publish_retries_total",
}

func loadAlertRules(t *testing.T) (string, map[string]alertRule) {
	t.Helper()
	raw, err := os.ReadFile(alertRulesPath)
	if err != nil {
		t.Fatalf("read rule file: %v", err)
	}
	var parsed struct {
		Groups []struct {
			Name  string      `yaml:"name"`
			Rules []alertRule `yaml:"rules"`
		} `yaml:"groups"`
	}
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("rule file is not valid YAML: %v", err)
	}
	rules := map[string]alertRule{}
	for _, g := range parsed.Groups {
		for _, r := range g.Rules {
			if _, dup := rules[r.Alert]; dup {
				t.Fatalf("alert %q declared twice", r.Alert)
			}
			rules[r.Alert] = r
		}
	}
	return string(raw), rules
}

// perSource is the D1 extraction: copy the instance out of the metric name into
// a source label before the increase, over a 10m sub-query whose 15s step is
// no coarser than the 15s scrape interval the file assumes: a coarser step
// skips scrapes, so a failure scraped just before a restart never reaches the
// increase (PR #866 round 1).
func perSource(counter string) string {
	return `increase(label_replace({__name__=~"semsource_.+_` + counter +
		`"}, "source", "$1", "__name__", "semsource_(.+)_` + counter + `")[10m:15s])`
}

func normalize(expr string) string { return strings.Join(strings.Fields(expr), " ") }

// spec: runtime-telemetry / SemSource ships example alert rules for ingest progress
func TestAlertRules_EachRuleReadsItsCountersPerSource(t *testing.T) {
	_, rules := loadAlertRules(t)
	const match = " and on(source, job, instance) "
	want := map[string]string{
		// Stalled: a positive retry increase AND a measured zero published
		// increase. Idle (all flat) fails the first operand; a missing
		// published series drops the sample instead of counting as zero.
		"SemSourceIngestStalled": perSource("publish_retries_total") + " > 0" + match +
			perSource("entities_published_total") + " == 0",
		// Slow: both increases positive.
		"SemSourceIngestSlow": perSource("publish_retries_total") + " > 0" + match +
			perSource("entities_published_total") + " > 0",
		// Loss: failed or dropped, each alone, whatever retries and published do
		// (a terminal first attempt counts failed with both flat).
		"SemSourceIngestLosingData": perSource("entities_failed_total") + " > 0 or " +
			perSource("entities_dropped_total") + " > 0",
	}
	if len(rules) != len(want) {
		t.Errorf("rule file declares %d alerts, want %d", len(rules), len(want))
	}
	for name, expr := range want {
		r, ok := rules[name]
		if !ok {
			t.Errorf("alert %s missing", name)
			continue
		}
		if got := normalize(r.Expr); got != expr {
			t.Errorf("%s expr\n got: %s\nwant: %s", name, got, expr)
		}
	}
}

// spec: runtime-telemetry / SemSource ships example alert rules for ingest progress
func TestAlertRules_NameOnlyRegisteredPublishCounters(t *testing.T) {
	_, rules := loadAlertRules(t)

	registry := metric.NewMetricsRegistry()
	if newPubMetrics(registry, "ast-source.ws") == nil {
		t.Fatal("newPubMetrics returned nil with a registry")
	}
	families, err := registry.PrometheusRegistry().Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	registered := map[string]bool{}
	for _, f := range families {
		registered[f.GetName()] = true
	}

	// Every expected counter is registered under the sanitised instance, and
	// the rule's own selector and label_replace pattern extract that instance.
	selector := regexp.MustCompile(`\{__name__=~"([^"]+)"\}, "source", "\$1", "__name__", "([^"]+)"`)
	for _, c := range alertCounters {
		name := "semsource_ast_source_ws_" + c
		if !registered[name] {
			t.Errorf("%s is not registered by newPubMetrics", name)
		}
	}
	for alert, r := range rules {
		matches := selector.FindAllStringSubmatch(r.Expr, -1)
		if len(matches) == 0 {
			t.Errorf("%s reads no per-source extraction", alert)
		}
		for _, m := range matches {
			// Prometheus anchors both regexes.
			sel := regexp.MustCompile("^(?:" + m[1] + ")$")
			ext := regexp.MustCompile("^(?:" + m[2] + ")$")
			hits := 0
			for name := range registered {
				if !sel.MatchString(name) {
					continue
				}
				hits++
				if !strings.HasPrefix(name, "semsource_ast_source_ws_") {
					t.Errorf("%s selector %q matches unrelated metric %s", alert, m[1], name)
					continue
				}
				if got := ext.ReplaceAllString(name, "$1"); got != "ast_source_ws" {
					t.Errorf("%s extracts source %q from %s, want ast_source_ws", alert, got, name)
				}
				suffix := strings.TrimPrefix(name, "semsource_ast_source_ws_")
				known := false
				for _, c := range alertCounters {
					known = known || suffix == c
				}
				if !known {
					t.Errorf("%s reads %s, not one of the four publish counters", alert, name)
				}
			}
			if hits != 1 {
				t.Errorf("%s selector %q matches %d registered metrics, want 1", alert, m[1], hits)
			}
		}
	}
}

// spec: runtime-telemetry / SemSource ships example alert rules for ingest progress
func TestAlertRules_AreAnnotatedReportOnlyAndNeverKeyOnDisappearance(t *testing.T) {
	raw, rules := loadAlertRules(t)
	for name, r := range rules {
		if strings.Contains(r.Expr, "absent") {
			t.Errorf("%s alerts on a series disappearing", name)
		}
		if strings.Contains(r.Expr, "publish_backpressure") {
			t.Errorf("%s reads publish_backpressure; the gauge alone cannot sustain a stall alert", name)
		}
		if r.Labels["severity"] == "" {
			t.Errorf("%s has no severity label", name)
		}
		if r.Annotations["summary"] == "" || r.Annotations["description"] == "" {
			t.Errorf("%s lacks a summary or description annotation", name)
		}
		if !strings.Contains(r.Annotations["description"], "Report-only") {
			t.Errorf("%s description does not say it is report-only", name)
		}
	}
	// The semantics the rules depend on are stated beside them, in the header.
	var header strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		if text, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok {
			header.WriteString(text + " ")
		}
	}
	for _, phrase := range []string{
		"REPORT-ONLY",
		"thresholds, routing and response are the operator's",
		"IDLE IS NOT STALLED",
		"on(source, job, instance)",
		"An observed decrease is",
		"Backpressure stays set from a retry until a successful publish",
		"Once the retry increase is zero, the gauge alone cannot",
		"MUST NOT BE COARSER THAN YOUR SCRAPE INTERVAL",
	} {
		if !strings.Contains(normalize(header.String()), phrase) {
			t.Errorf("rule file header does not state %q", phrase)
		}
	}
}
