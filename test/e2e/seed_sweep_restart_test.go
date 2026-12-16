//go:build e2e

package e2e

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// TestE2E_ConfigAndMediaSweepAcrossRestart runs the binary on a small config
// source and a small image source, so each settles at once after a boot. A
// file of each deleted while the binary is stopped is marked after the next
// boot, and one put back while it is stopped loses its marker after the one
// after that.
//
// spec: entity-staleness / Config-file entities go stale with their manifest
// spec: entity-staleness / Media entities go stale with their file
func TestE2E_ConfigAndMediaSweepAcrossRestart(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)

	const manifest = "module example.com/gone\n\ngo 1.22\n"
	writePNG := func(rel string) {
		t.Helper()
		path := filepath.Join(workDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
			t.Fatal(err)
		}
	}
	writeFixtureFile(t, workDir, "svc/gone/go.mod", manifest)
	writeFixtureFile(t, workDir, "svc/keep/go.mod", "module example.com/keep\n\ngo 1.22\n")
	writePNG("img/gone.png")
	writePNG("img/keep.png")
	data, err := json.Marshal(map[string]any{
		"namespace": "e2eseedsweep", "http_port": httpPort, "metrics": map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "config", "paths": []string{"svc"}, "watch": true},
			{"type": "image", "paths": []string{"img"}, "watch": true},
		},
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

	// waitMarked waits until every entity of the file carries the marker, or
	// none does, and reports a file that never gets there.
	waitMarked := func(predicate, suffix string, want bool) {
		t.Helper()
		var total, stale int
		for deadline := time.Now().Add(100 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
			total, stale = 0, 0
			for _, e := range readEntityStates(t, nc) {
				if !hasObjectSuffix(e, predicate, suffix) {
					continue
				}
				total++
				if hasPredicateValue(e, "entity.lifecycle.stale") {
					stale++
				}
			}
			if total > 0 && ((want && stale == total) || (!want && stale == 0)) {
				return
			}
		}
		t.Errorf("%s: %d of %d entities are marked, want marked %v", suffix, stale, total, want)
	}
	const configPred, mediaPred = "source.config.file-path", "source.media.file-path"
	check := func(goneMarked bool) {
		t.Helper()
		waitMarked(configPred, "gone/go.mod", goneMarked)
		waitMarked(mediaPred, "gone.png", goneMarked)
		waitMarked(configPred, "keep/go.mod", false)
		waitMarked(mediaPred, "keep.png", false)
	}
	check(false)

	stop()
	for _, p := range []string{"svc/gone/go.mod", "img/gone.png"} {
		if err := os.Remove(filepath.Join(workDir, p)); err != nil {
			t.Fatal(err)
		}
	}
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	check(true)
	if t.Failed() {
		t.FailNow() // no marker to clear
	}

	stop()
	writeFixtureFile(t, workDir, "svc/gone/go.mod", manifest)
	writePNG("img/gone.png")
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	check(false)
}

func hasObjectSuffix(e entityPayload, predicate, suffix string) bool {
	for _, tr := range e.Triples {
		if s, ok := tr.Object.(string); ok && tr.Predicate == predicate && strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}
