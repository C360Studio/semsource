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

// TestE2E_DocumentRouteDrawsOneEntity runs the binary on a guide and a go.mod
// and asks the document route for the graph of one passage, one dependency and
// the guide itself, by full ID, as the workbench does to open a result. Each
// reply holds exactly that entity, though every passage's ID starts with the
// guide's.
//
// spec: source-workbench / A result opens in the graph view
func TestE2E_DocumentRouteDrawsOneEntity(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)

	fixture := filepath.Join(t.TempDir(), "graphdoc")
	writeFixtureFile(t, fixture, "docs/guide.md", "# Guide\n\n## Setup\n\nSet up the sensor.\n\n## Use\n\nRead the sensor.\n")
	writeFixtureFile(t, fixture, "go.mod", "module example.com/graphdoc\n\ngo 1.23\n\nrequire example.com/dep v1.2.3\n")
	data, err := json.MarshalIndent(map[string]any{
		"namespace": "e2edocgraph",
		"http_port": httpPort,
		"metrics":   map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "docs", "paths": []string{filepath.Join(fixture, "docs")}, "watch": false},
			{"type": "config", "paths": []string{fixture}, "watch": false},
		},
	}, "", "  ")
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
	waitForIndexReady(t, httpPort, 120*time.Second)

	var passage, dependency, guide string
	for _, e := range readEntityStates(t, nc) {
		switch {
		case strings.Contains(e.ID, ".web.chunk."):
			passage = e.ID
		case strings.Contains(e.ID, ".config.dependency."):
			dependency = e.ID
		case strings.Contains(e.ID, ".web.doc."):
			guide = e.ID
		}
	}
	if passage == "" || dependency == "" || guide == "" {
		t.Fatalf("passage %q, dependency %q, guide %q", passage, dependency, guide)
	}

	for _, id := range []string{passage, dependency, guide} {
		reply := askFusion(t, httpPort, "doc-context/context", map[string]any{"query": id, "want": []string{"graph"}})
		if n := onlyNode(t, reply); n.Handle != id {
			t.Errorf("%s: answered node %s", id, n.Handle)
		}
		if reply.Graph == nil || len(reply.Graph.Nodes) != 1 || reply.Graph.Nodes[0].Handle != id ||
			len(reply.Graph.Nodes[0].Facts) == 0 || reply.Graph.Truncated {
			t.Fatalf("%s: graph = %+v, want that one entity with its facts", id, reply.Graph)
		}
		// A dependency stores no link of its own; its graph is its facts.
		if id != dependency && !slices.ContainsFunc(reply.Graph.Edges, func(e graphEdge) bool {
			return e.Source == passage && e.Target == guide
		}) {
			t.Errorf("%s: graph edges = %+v, want the passage in its guide", id, reply.Graph.Edges)
		}
	}
}
