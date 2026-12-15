//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// TestE2E_DocStaleSweepAcrossRestart runs the binary on the relative docs
// roots README.md and docs/guides, deletes a document of each while it is
// stopped, and restarts it: docs/guides is swept without waiting for the
// missing README.md, a recreated document loses its marker, and README.md is
// marked once the startup wait for late checkouts, about four minutes, is over.
//
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestE2E_DocStaleSweepAcrossRestart(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)

	const guide = "# Guide\n\nHow to use it.\n"
	writeFixtureFile(t, workDir, "README.md", "# Readme\n\nWhat it is.\n")
	writeFixtureFile(t, workDir, "docs/guides/a.md", guide)
	writeFixtureFile(t, workDir, "docs/guides/keep.md", "# Keep\n\nStays.\n")
	data, err := json.Marshal(map[string]any{
		"namespace": "e2edocsweep", "http_port": httpPort, "metrics": map[string]any{"port": freePort(t)},
		"sources": []map[string]any{{"type": "docs", "paths": []string{"README.md", "docs/guides"}, "watch": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(workDir, "semsource.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	stop := upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	defer func() { stop() }()
	waitForDrained(t, httpPort, nc, 120*time.Second)

	// marked counts a root's entities at path, and how many carry the marker.
	marked := func(system, path string) (total, stale int) {
		for _, e := range readEntityStates(t, nc) {
			if strings.Split(e.ID, ".")[2] != system || !hasObject(e, "source.doc.file-path", path) {
				continue
			}
			total++
			if hasPredicateValue(e, "entity.lifecycle.stale") {
				stale++
			}
		}
		return total, stale
	}
	waitMarked := func(system, path string, want bool, within time.Duration) {
		t.Helper()
		var total, stale int
		for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(time.Second) {
			total, stale = marked(system, path)
			if total > 0 && ((want && stale == total) || (!want && stale == 0)) {
				return
			}
		}
		t.Fatalf("%s %s: %d of %d entities are marked, want marked %v", system, path, stale, total, want)
	}
	waitMarked("docs-guides", "a.md", false, 30*time.Second)
	waitMarked("README-md", ".", false, 30*time.Second)

	stop()
	for _, p := range []string{"README.md", "docs/guides/a.md"} {
		if err := os.Remove(filepath.Join(workDir, p)); err != nil {
			t.Fatal(err)
		}
	}
	restarted := time.Now()
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	waitMarked("docs-guides", "a.md", true, 120*time.Second)
	waitMarked("docs-guides", "keep.md", false, time.Second*5)
	writeFixtureFile(t, workDir, "docs/guides/a.md", guide)
	waitMarked("docs-guides", "a.md", false, 60*time.Second)

	const wait = 7 * time.Minute
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < wait {
		t.Skipf("README.md needs %s of test time for the startup wait; run with a longer -timeout", wait)
	}
	waitMarked("README-md", ".", true, wait-time.Since(restarted))
	if _, err := os.Lstat(filepath.Join(workDir, "README.md")); !os.IsNotExist(err) {
		t.Errorf("README.md is back (%v); the source must not create it", err)
	}
}

func hasObject(e entityPayload, predicate, object string) bool {
	for _, tr := range e.Triples {
		if s, ok := tr.Object.(string); ok && tr.Predicate == predicate && s == object {
			return true
		}
	}
	return false
}
