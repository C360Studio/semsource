//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// TestE2E_LifecyclePassLinksDocMentions runs the binary on a module whose doc
// names one function and one file, then asks for a lifecycle pass. graph-ingest
// must accept the links group reconcile and graph-index must confirm the
// candidates, so the passage gains exactly those two edges.
//
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestE2E_LifecyclePassLinksDocMentions(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)

	fixture := filepath.Join(t.TempDir(), "links")
	files := map[string]string{
		"go.mod":        "module example.com/links\n\ngo 1.23\n",
		"ctl/ctl.go":    "package ctl\n\n// NewController builds a controller.\nfunc NewController() int { return 1 }\n",
		"docs/guide.md": "# Guide\n\nCall `NewController` from `ctl/ctl.go`; `Missing` names nothing.\n",
	}
	for name, body := range files {
		p := filepath.Join(fixture, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const org = "e2elinks"
	cfg := map[string]any{
		"namespace": org,
		"http_port": httpPort,
		"metrics":   map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "ast", "path": fixture, "language": "go", "watch": false},
			{"type": "docs", "paths": []string{filepath.Join(fixture, "docs")}, "watch": false},
		},
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(workDir, "semsource.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	nc, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatalf("connect to NATS: %v", err)
	}
	defer nc.Close()
	stop := upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	defer stop()
	waitForDrained(t, httpPort, nc, 120*time.Second)
	// The linker asks graph-index; before its initial build it refuses.
	waitForIndexReady(t, httpPort, 120*time.Second)

	var fn, file, passage string
	for _, e := range readEntityStates(t, nc) {
		switch {
		case strings.HasSuffix(e.ID, ".golang.function.ctl-ctl-go-NewController"):
			fn = e.ID
		case strings.HasSuffix(e.ID, ".golang.file.ctl-ctl-go"):
			file = e.ID
		case hasPredicateValue(e, "source.doc.mention"):
			passage = e.ID
		}
	}
	if fn == "" || file == "" || passage == "" {
		t.Fatalf("fixture entities: function %q, file %q, passage %q", fn, file, passage)
	}

	// An absent-set request owned by no root judges no entity, so it marks
	// nothing; the linker runs over the whole authority all the same.
	req, err := json.Marshal(map[string]any{
		"org": org, "systems": []string{"none"}, "reason": "path_missing", "owner": "e2e-no-root", "absent": []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nc.Request("graph.lifecycle.run", req, 10*time.Second); err != nil {
		t.Fatalf("lifecycle run request: %v", err)
	}

	want := []string{file, fn}
	slices.Sort(want)
	var got []string
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		got = nil
		for _, e := range readEntityStates(t, nc) {
			if e.ID != passage {
				continue
			}
			for _, tr := range e.Triples {
				if tr.Predicate == "doc.link.mentions" {
					if s, ok := tr.Object.(string); ok {
						got = append(got, s)
					}
				}
			}
		}
		slices.Sort(got)
		if slices.Equal(got, want) {
			return
		}
	}
	t.Fatalf("passage %s links = %v, want %v", passage, got, want)
}
