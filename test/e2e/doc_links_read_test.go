//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// fusionRef, fusionNode and fusionReply decode the parts of a fusion reply the
// doc-link scenarios read.
type fusionRef struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Fragment string `json:"fragment"`
	Line     int    `json:"line"`
}

type fusionNode struct {
	Name      string                 `json:"name"`
	Handle    string                 `json:"handle"`
	Relations map[string][]fusionRef `json:"relations"`
}

type graphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type fusionReply struct {
	Nodes      []fusionNode `json:"nodes"`
	Dependents map[string]struct {
		Entries []struct {
			Handle string `json:"handle"`
		} `json:"entries"`
		Complete bool `json:"complete"`
	} `json:"dependents"`
	Unlinked map[string]struct {
		Mentions []string `json:"mentions"`
		Complete bool     `json:"complete"`
	} `json:"unlinked_mentions"`
	Graph *struct {
		Nodes []struct {
			Handle string `json:"handle"`
			Facts  []struct {
				Predicate string `json:"predicate"`
				Value     any    `json:"value"`
			} `json:"facts"`
		} `json:"nodes"`
		Edges     []graphEdge `json:"edges"`
		Truncated bool        `json:"truncated"`
	} `json:"graph"`
}

// TestE2E_DocCodeLinksReadBothWays runs the binary on a module whose guide
// names code, lets the lifecycle pass link it, and reads the links through
// code_context and doc_context. It then removes a linked function from a file
// that still exists and restarts: once the function is marked symbol_removed,
// neither answer shows the link.
//
// spec: doc-code-links / Doc and code answers show links both ways
// spec: doc-code-links / A link goes away with its passage or its target
// spec: doc-code-links / The lifecycle pass alone links a mention to exactly one live code entity
func TestE2E_DocCodeLinksReadBothWays(t *testing.T) {
	natsURL, cleanup := startNATS(t)
	defer cleanup()
	binPath := buildBinary(t)
	workDir := t.TempDir()
	httpPort, wsPort := freePort(t), freePort(t)

	fixture := filepath.Join(t.TempDir(), "links")
	ctlGo := "package ctl\n\n// NewController builds a controller.\nfunc NewController() int { return 1 }\n\n" +
		"// Use calls NewController.\nfunc Use() int { return NewController() }\n"
	subscribe := "\n// subscribeQueries is removed later.\nfunc subscribeQueries() {}\n"
	files := map[string]string{
		"go.mod":         "module example.com/links\n\ngo 1.23\n",
		"ctl/ctl.go":     ctlGo + subscribe,
		"a/a.go":         "package a\n\n// Start starts a.\nfunc Start() {}\n",
		"b/b.go":         "package b\n\n// Start starts b.\nfunc Start() {}\n",
		"other/b/b.go":   "package b\n\n// Start starts the other b.\nfunc Start() {}\n",
		"docs/guide.md":  "# Guide\n\nCall `NewController` from `ctl/ctl.go`; `Missing` names nothing. See [ctl](../ctl/).\n",
		"docs/starts.md": "# Starts\n\nUse `a.Start`, not `b.Start` or `Start`. `subscribeQueries` is internal.\n",
	}
	for name, body := range files {
		writeFixtureFile(t, fixture, name, body)
	}
	const org = "e2elinkread"
	cfg := map[string]any{
		"namespace": org,
		"http_port": httpPort,
		"metrics":   map[string]any{"port": freePort(t)},
		"sources": []map[string]any{
			{"type": "ast", "path": fixture, "language": "go", "watch": false},
			{"type": "docs", "paths": []string{fixture}, "watch": false},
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
	defer func() { stop() }()
	waitForDrained(t, httpPort, nc, 120*time.Second)
	waitForIndexReady(t, httpPort, 120*time.Second)

	ids := map[string]string{}
	suffixes := map[string]string{
		"fn": ".golang.function.ctl-ctl-go-NewController", "use": ".golang.function.ctl-ctl-go-Use",
		"sub": ".golang.function.ctl-ctl-go-subscribeQueries", "file": ".golang.file.ctl-ctl-go",
		"folder": ".code.folder.ctl", "aStart": ".golang.function.a-a-go-Start",
	}
	for _, e := range readEntityStates(t, nc) {
		for key, suffix := range suffixes {
			if strings.HasSuffix(e.ID, suffix) {
				ids[key] = e.ID
			}
		}
		for _, tr := range e.Triples {
			if tr.Predicate == "source.doc.file-path" && hasPredicateValue(e, "source.doc.mention") {
				ids[fmt.Sprint(tr.Object)] = e.ID
			}
		}
	}
	guide, starts := ids["docs/guide.md"], ids["docs/starts.md"]
	if len(ids) != len(suffixes)+2 {
		t.Fatalf("fixture entities = %v", ids)
	}

	runLifecyclePass(t, nc, map[string]any{
		"org": org, "systems": []string{"none"}, "reason": "path_missing", "owner": "e2e-no-root", "absent": []string{},
	})
	waitForLinks(t, nc, guide, ids["file"], ids["fn"], ids["folder"])
	waitForLinks(t, nc, starts, ids["aStart"], ids["sub"])

	// The governing passage shows on the symbol and its folder, with the
	// passage's path and section, and impact still names only the caller.
	guideRef := fusionRef{Name: "Guide", Path: "docs/guide.md", Fragment: "guide"}
	for _, seed := range []string{ids["fn"], "ctl"} {
		n := onlyNode(t, askFusion(t, httpPort, "code-context/context", map[string]any{"query": seed}))
		if got := n.Relations["mentioned_in"]; !slices.Equal(got, []fusionRef{guideRef}) {
			t.Errorf("code_context %s mentioned_in = %+v, want [%+v]", seed, got, guideRef)
		}
	}
	impact := askFusion(t, httpPort, "code-context/impact", map[string]any{"query": ids["fn"], "dependents": map[string]any{}})
	// No kind's list is provably whole yet, so complete is always false (#670).
	if d := impact.Dependents[ids["fn"]]; len(d.Entries) != 1 || d.Entries[0].Handle != ids["use"] || d.Complete {
		t.Errorf("code_impact dependents = %+v, want only %s and complete false", d, ids["use"])
	}

	// A passage shows each linked target with its code path and line, and
	// lists the mentions that did not link.
	reply := askFusion(t, httpPort, "doc-context/context", map[string]any{"query": guide})
	wantMentions := []fusionRef{{Name: "ctl", Path: "ctl"}, {Name: "ctl.go", Path: "ctl/ctl.go", Line: 1},
		{Name: "NewController", Path: "ctl/ctl.go", Line: 4}}
	if got := onlyNode(t, reply).Relations["mentions"]; !slices.Equal(got, wantMentions) {
		t.Errorf("doc_context guide mentions = %+v, want %+v", got, wantMentions)
	}
	if u := reply.Unlinked[guide]; !u.Complete || !slices.Equal(u.Mentions, []string{"Missing"}) {
		t.Errorf("guide unlinked = %+v, want [Missing], complete", u)
	}
	assertStarts(t, httpPort, starts, []string{"Start", "subscribeQueries"}, []string{"b.Start", "Start"})

	// Remove subscribeQueries from a file that still exists and restart.
	stop()
	writeFixtureFile(t, fixture, "ctl/ctl.go", ctlGo)
	stop = upgradeStartWriter(t, binPath, configPath, workDir, natsURL, httpPort, wsPort)
	waitForDrained(t, httpPort, nc, 120*time.Second)
	waitForIndexReady(t, httpPort, 120*time.Second)
	// With watch off nothing asks for a pass after the restart; ask for the
	// one the AST source sends for its root, until the edit is judged.
	owner := objectsOf(readEntityStates(t, nc), ids["file"], "source.lifecycle.owner")
	if len(owner) != 1 {
		t.Fatalf("file owner = %v, want one", owner)
	}
	pass := map[string]any{"org": org, "systems": []string{"links"}, "root_path": fixture, "reason": "path_missing", "owner": owner[0]}
	waitForMarker(t, nc, pass, ids["sub"], "symbol_removed")

	n := onlyNode(t, askFusion(t, httpPort, "code-context/context", map[string]any{"query": ids["sub"]}))
	if got := n.Relations["mentioned_in"]; got != nil {
		t.Errorf("code_context on removed subscribeQueries mentioned_in = %+v, want none", got)
	}
	assertStarts(t, httpPort, starts, []string{"Start"}, []string{"b.Start", "Start", "subscribeQueries"})
}

// assertStarts checks the starts passage's linked targets by name and its
// unlinked mentions.
func assertStarts(t *testing.T, httpPort int, starts string, linked, unlinked []string) {
	t.Helper()
	reply := askFusion(t, httpPort, "doc-context/context", map[string]any{"query": starts})
	var names []string
	for _, r := range onlyNode(t, reply).Relations["mentions"] {
		names = append(names, r.Name)
	}
	if !slices.Equal(names, linked) {
		t.Errorf("doc_context starts mentions = %v, want %v", names, linked)
	}
	if u := reply.Unlinked[starts]; !u.Complete || !slices.Equal(u.Mentions, unlinked) {
		t.Errorf("starts unlinked = %+v, want %v, complete", u, unlinked)
	}
}

func writeFixtureFile(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runLifecyclePass asks for one lifecycle pass. A pass that judges no entity
// still runs the linker over the whole authority.
func runLifecyclePass(t *testing.T, nc *nats.Conn, pass map[string]any) {
	t.Helper()
	req, err := json.Marshal(pass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nc.Request("graph.lifecycle.run", req, 10*time.Second); err != nil {
		t.Fatalf("lifecycle run request: %v", err)
	}
}

// waitForLinks waits until passage links exactly to targets.
func waitForLinks(t *testing.T, nc *nats.Conn, passage string, targets ...string) {
	t.Helper()
	want := slices.Sorted(slices.Values(targets))
	var got []string
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		got = objectsOf(readEntityStates(t, nc), passage, "doc.link.mentions")
		slices.Sort(got)
		if slices.Equal(got, want) {
			return
		}
	}
	t.Fatalf("passage %s links = %v, want %v", passage, got, want)
}

// waitForMarker asks for pass until id carries the stale marker reason.
func waitForMarker(t *testing.T, nc *nats.Conn, pass map[string]any, id, reason string) {
	t.Helper()
	var got []string
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		runLifecyclePass(t, nc, pass)
		got = objectsOf(readEntityStates(t, nc), id, "entity.lifecycle.stale")
		if slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, reason) }) {
			return
		}
	}
	t.Fatalf("%s stale marker = %v, want %s", id, got, reason)
}

func objectsOf(entities []entityPayload, id, predicate string) []string {
	var out []string
	for _, e := range entities {
		if e.ID != id {
			continue
		}
		for _, tr := range e.Triples {
			if tr.Predicate == predicate {
				out = append(out, fmt.Sprint(tr.Object))
			}
		}
	}
	return out
}

func onlyNode(t *testing.T, r fusionReply) fusionNode {
	t.Helper()
	if len(r.Nodes) != 1 {
		t.Fatalf("reply nodes = %+v, want one", r.Nodes)
	}
	return r.Nodes[0]
}

// askFusion posts one request to a fusion route and decodes the reply.
func askFusion(t *testing.T, httpPort int, route string, req map[string]any) fusionReply {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/%s", httpPort, route), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", route, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s %v: status %d: %s", route, req, resp.StatusCode, raw)
	}
	var r fusionReply
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("decode %s reply: %v\n%s", route, err, raw)
	}
	return r
}
