//go:build qualification

// Package setup03a qualifies a compiled SemSource through its public wire interfaces.
package setup03a

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type observation struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail any    `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
}
type report struct {
	CorpusVersion   string         `json:"corpus_version"`
	Profile         string         `json:"profile"`
	SemEngineSlices []int          `json:"semengine_slices"`
	Started         time.Time      `json:"started"`
	BinarySHA256    string         `json:"binary_sha256"`
	CorpusSHA256    string         `json:"corpus_sha256"`
	Configuration   map[string]any `json:"configuration"`
	NATSContainer   string         `json:"nats_container"`
	Observations    []observation  `json:"observations"`
}
type harness struct {
	t                                                            *testing.T
	ctx                                                          context.Context
	out, source, binary, configPath, container, natsURL, httpURL string
	nc                                                           *nats.Conn
	js                                                           jetstream.JetStream
	cmd                                                          *exec.Cmd
	done                                                         chan error
	exited                                                       chan struct{}
	exitErr                                                      error
	log                                                          *os.File
	starts                                                       int
	result                                                       report
	ids                                                          map[string]string
	// GRAPH removes what graph-ingest has applied (#160), so authentic
	// envelopes are captured off a core subscription as they are published,
	// never read back from the stream. captureMu guards captured, which the
	// subscription callback appends to.
	captureMu   sync.Mutex
	captured    []capturedEnvelope
	connections int
}

// capturedEnvelope is one graph.ingest.entity publication seen by the
// harness's core subscription, headers included so Nats-Msg-Id is evidence.
type capturedEnvelope struct {
	Connection int         `json:"connection"`
	Subject    string      `json:"subject"`
	Header     nats.Header `json:"header,omitempty"`
	Data       []byte      `json:"-"`
}
type exact struct {
	Entity *struct {
		ID      string `json:"id"`
		Version uint64 `json:"version"`
		Triples []struct {
			Predicate string `json:"predicate"`
			Object    any    `json:"object"`
		} `json:"triples"`
	} `json:"entity"`
	Revision       uint64 `json:"kv_revision"`
	LegacyRevision uint64 `json:"kvRevision"`
}
type node struct {
	Name, Path, Body, Handle string
	BodyReason               string                                   `json:"body_reason"`
	Relations                map[string][]struct{ Name, Path string } `json:"relations"`
}
type fused struct {
	Provenance string `json:"provenance"`
	Nodes      []node `json:"nodes"`
	Deferred   bool   `json:"deferred"`
	Unhydrated []any  `json:"unhydrated"`
	Misses     []any  `json:"misses"`
}

type processExit struct {
	PID      int    `json:"pid"`
	Forced   bool   `json:"forced"`
	Observed bool   `json:"observed"`
	ExitCode int    `json:"exit_code"`
	Signal   string `json:"signal,omitempty"`
}

// TestKnownAnswerCorpus is the SETUP 03A qualification lane; its neural
// profile is the Tier 1 acceptance run.
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: Tier 1 acceptance needs a reachable, identified provider
func TestKnownAnswerCorpus(t *testing.T) {
	binary, out := os.Getenv("SETUP03A_BINARY"), os.Getenv("SETUP03A_OUT")
	if binary == "" || out == "" {
		t.Fatal("SETUP03A_BINARY and SETUP03A_OUT are required; qualification never silently skips")
	}
	profile := os.Getenv("SETUP03A_PROFILE")
	if profile == "" {
		profile = "bm25"
	}
	if profile != "foundation" && profile != "bm25" && profile != "neural" {
		t.Fatalf("unknown profile %q", profile)
	}
	if profile == "neural" && os.Getenv("SETUP03A_PROVIDER") == "" {
		t.Fatal("neural qualification requires a real SETUP03A_PROVIDER endpoint")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	h := &harness{t: t, ctx: ctx, out: out, binary: binary, ids: map[string]string{}}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	h.result = report{CorpusVersion: "1", Profile: profile, SemEngineSlices: []int{0, 1}, Started: time.Now().UTC()}
	switch profile {
	case "foundation":
		h.result.SemEngineSlices = []int{0}
	case "neural":
		h.result.SemEngineSlices = []int{0, 2}
	}
	defer h.finish()
	b, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(b)
	h.result.BinarySHA256 = hex.EncodeToString(digest[:])
	h.fixture()
	h.broker()
	h.configure(profile)
	if profile == "neural" {
		h.providerMetrics("before")
	}
	h.start()
	if !h.check("ingestion_ready", 60*time.Second, func() (any, error) {
		raw, err := h.rpc("graph.query.status", map[string]any{})
		if err != nil {
			return nil, err
		}
		var status struct {
			Phase   string `json:"phase"`
			Total   int    `json:"total_entities"`
			Sources []struct {
				Offered   int64 `json:"offered_total"`
				Delivered int64 `json:"delivered_total"`
				Lost      int64 `json:"lost_total"`
				SeedLost  int64 `json:"seed_lost"`
			} `json:"sources"`
		}
		if err = json.Unmarshal(raw, &status); err != nil {
			return nil, err
		}
		if status.Phase != "ready" || status.Total < 6 {
			return json.RawMessage(raw), fmt.Errorf("phase=%s entities=%d", status.Phase, status.Total)
		}
		for _, source := range status.Sources {
			if source.Offered != source.Delivered || source.Lost != 0 || source.SeedLost != 0 {
				return json.RawMessage(raw), fmt.Errorf("source delivery unsettled: offered=%d delivered=%d lost=%d seed_lost=%d", source.Offered, source.Delivered, source.Lost, source.SeedLost)
			}
		}
		return json.RawMessage(raw), nil
	}) {
		return
	}
	if profile == "neural" {
		h.semanticReady("semantic_index_ready", 120*time.Second)
	}
	h.resolveIdentity()
	h.structural("initial", false)
	h.queries("cold")
	if profile == "neural" {
		h.providerMetrics("after_cold")
	}
	h.queries("warm")
	if profile == "neural" {
		h.providerMetrics("after_warm")
		h.check("neural_paraphrase", 30*time.Second, func() (any, error) {
			f, queryErr := h.fuse("doc", "context", "where should a blue package be sent", 10)
			if queryErr != nil {
				return f, queryErr
			}
			// The answer must come through the embedding list: a word-only
			// answer (provenance lexical) would pass on the shared word "blue".
			if f.Provenance != "embedding" {
				return f, fmt.Errorf("paraphrase provenance=%q, want embedding", f.Provenance)
			}
			for _, n := range f.Nodes {
				if strings.Contains(n.Body, "north depot") {
					return f, nil
				}
			}
			return f, errors.New("paraphrase did not retrieve north-depot passage")
		})
	}
	if profile != "foundation" {
		h.check("graph_search_public_query", 30*time.Second, func() (any, error) {
			raw, err := h.rpc("graph.query.searchGraph", map[string]any{"query": "cobalt lantern routing"})
			if err != nil {
				return nil, err
			}
			var v struct {
				Data struct {
					Text *struct {
						Matches []json.RawMessage `json:"matches"`
					} `json:"text"`
				} `json:"data"`
			}
			if err = json.Unmarshal(raw, &v); err != nil {
				return nil, err
			}
			if v.Data.Text == nil || len(v.Data.Text.Matches) == 0 {
				return json.RawMessage(raw), errors.New("searchGraph returned no corpus entities")
			}
			return json.RawMessage(raw), nil
		})
	}
	alphaPath := filepath.Join(h.source, "alpha/greet.go")
	original, err := os.ReadFile(alphaPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := bytes.Replace(original, []byte("return Greet()"), []byte("return Farewell()"), 1)
	if err = os.WriteFile(alphaPath, edited, 0644); err != nil {
		t.Fatal(err)
	}
	h.structural("edited", true)
	if err = os.Remove(alphaPath); err != nil {
		t.Fatal(err)
	}
	h.lifecycle("deleted")
	h.check("deleted_retains_stale_history", 30*time.Second, func() (any, error) {
		e, err := h.entity(h.ids["run"])
		if err != nil {
			return e, err
		}
		if value(e, "entity.lifecycle.stale") == nil {
			return e, errors.New("deleted entity is retained but lacks stale marker")
		}
		return e, nil
	})
	h.check("deleted_query_visibility", 10*time.Second, func() (any, error) {
		f, err := h.fuse("code", "context", "Run", 10)
		if err != nil {
			return f, err
		}
		if len(f.Nodes) != 1 {
			return f, fmt.Errorf("retained Run results=%d want 1", len(f.Nodes))
		}
		return f, nil
	})
	if err = os.WriteFile(alphaPath, edited, 0644); err != nil {
		t.Fatal(err)
	}
	h.lifecycle("recreated")
	h.check("recreated_same_identity_not_stale", 30*time.Second, func() (any, error) {
		e, err := h.entity(h.ids["run"])
		if err != nil {
			return e, err
		}
		if value(e, "entity.lifecycle.stale") != nil {
			return e, errors.New("recreated entity still marked stale")
		}
		return e, nil
	})
	h.structural("recreated", true)
	h.checkedStop("application_restart_checked_exit", false)
	h.start()
	h.structural("application_restart", true)
	h.pendingBrokerRestart(edited)
	h.rpcCollision()
}

func (h *harness) fixture() {
	h.t.Helper()
	h.source = filepath.Join(h.out, "source")
	var hashInput []byte
	err := filepath.WalkDir("fixtures/v1", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, e := filepath.Rel("fixtures/v1", path)
		if e != nil {
			return e
		}
		dest := filepath.Join(h.source, rel)
		if d.IsDir() {
			return os.MkdirAll(dest, 0755)
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		hashInput = append(hashInput, []byte(rel)...)
		hashInput = append(hashInput, data...)
		return os.WriteFile(dest, data, 0644)
	})
	if err != nil {
		h.t.Fatal(err)
	}
	sum := sha256.Sum256(hashInput)
	h.result.CorpusSHA256 = hex.EncodeToString(sum[:])
	raw, err := os.ReadFile("fixtures/v1/manifest.json")
	if err != nil {
		h.t.Fatal(err)
	}
	var m struct {
		IDs map[string]string `json:"expected_entities"`
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		h.t.Fatal(err)
	}
	h.ids = m.IDs
}
func (h *harness) command(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(h.ctx, 45*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
}
func (h *harness) broker() {
	h.t.Helper()
	image := os.Getenv("SETUP03A_NATS_IMAGE")
	if image == "" {
		image = "nats:2.15.4-alpine@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523"
	}
	name := fmt.Sprintf("semsource-setup03a-%d-%d", os.Getpid(), time.Now().UnixNano())
	// Address the broker by its unique name, never by docker's output: a run
	// that pulls the image prints progress there too, and the name still finds
	// the container if docker returns an uncertain outcome.
	h.container = name
	h.result.NATSContainer = name
	out, err := h.command("docker", "run", "-d", "--name", name, "--label", "semsource.qualification=setup03a", "--cpus", "1", "--memory", "512m", "-p", "127.0.0.1::4222", image, "-js", "-sd", "/data")
	if err != nil {
		h.t.Fatalf("broker: %v: %s", err, out)
	}
	out, err = h.command("docker", "port", h.container, "4222/tcp")
	if err != nil {
		h.t.Fatal(err)
	}
	h.natsURL = "nats://" + strings.TrimSpace(string(out))
	h.connect()
	info, err := h.command("docker", "inspect", h.container)
	if err != nil {
		h.t.Fatal(err)
	}
	h.save("nats-inspect.json", info)
}
func (h *harness) connect() {
	h.t.Helper()
	// Docker may assign a new ephemeral host port after restart. Read the
	// binding from the same owned container instead of guessing it persisted.
	port, portErr := h.command("docker", "port", h.container, "4222/tcp")
	if portErr != nil {
		h.t.Fatal(portErr)
	}
	h.natsURL = "nats://" + strings.TrimSpace(string(port))
	if h.nc != nil {
		h.nc.Close()
	}
	var last error
	if !h.poll(20*time.Second, func() bool {
		// NoEcho: the harness's own replay of a captured envelope must not be
		// captured back as if the application had published it.
		h.nc, last = nats.Connect(h.natsURL, nats.Timeout(time.Second), nats.NoReconnect(), nats.NoEcho())
		return last == nil
	}) {
		h.t.Fatalf("NATS readiness: %v", last)
	}
	var err error
	h.js, err = jetstream.New(h.nc)
	if err != nil {
		h.t.Fatal(err)
	}
	h.captureEntities()
}

// captureEntities subscribes (core NATS, not a JetStream consumer) to every
// graph.ingest.entity publication on this connection. The flush returns once
// the server holds the interest, so nothing published after connect() is
// missed. The subscription ends when the connection is closed.
func (h *harness) captureEntities() {
	h.t.Helper()
	h.connections++
	connection := h.connections
	if _, err := h.nc.Subscribe("graph.ingest.entity", func(m *nats.Msg) {
		envelope := capturedEnvelope{Connection: connection, Subject: m.Subject, Header: m.Header, Data: bytes.Clone(m.Data)}
		h.captureMu.Lock()
		defer h.captureMu.Unlock()
		h.captured = append(h.captured, envelope)
	}); err != nil {
		h.t.Fatalf("subscribe graph.ingest.entity: %v", err)
	}
	if err := h.nc.Flush(); err != nil {
		h.t.Fatalf("flush graph.ingest.entity subscription: %v", err)
	}
}

// capturedFor returns, oldest first, the captured envelopes whose payload is
// the entity id itself (not one that merely references it).
func (h *harness) capturedFor(id string) []capturedEnvelope {
	h.captureMu.Lock()
	defer h.captureMu.Unlock()
	var out []capturedEnvelope
	for _, envelope := range h.captured {
		var decoded struct {
			Payload struct {
				ID string `json:"id"`
			} `json:"payload"`
		}
		if json.Unmarshal(envelope.Data, &decoded) == nil && decoded.Payload.ID == id {
			out = append(out, envelope)
		}
	}
	return out
}

// Ports handed to the binary come from below the ephemeral ranges (Linux
// 32768+, macOS 49152+), so an outbound socket opened between freePort's probe
// and the binary's bind cannot be assigned the same port (#530). The start
// is offset by PID so concurrent test processes rarely probe the same ports.
const portLow, portHigh = 20000, 32000

var testPorts = newPortAllocator(portLow, portHigh, os.Getpid(), bindable)

// freePort returns a TCP port that is free on 127.0.0.1, below the ephemeral
// range, and never handed out before in this process.
func freePort(t *testing.T) int {
	t.Helper()
	port, err := testPorts.take()
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	return port
}

// portAllocator hands out each port in [low, high) at most once per process.
type portAllocator struct {
	mu        sync.Mutex
	low, high int
	next      int
	used      map[int]bool
	probe     func(port int) bool
}

func newPortAllocator(low, high, seed int, probe func(int) bool) *portAllocator {
	return &portAllocator{low: low, high: high, next: low + seed%(high-low), used: map[int]bool{}, probe: probe}
}

// take returns the next port that was never handed out and passes probe,
// trying each port in the range at most once per call.
func (a *portAllocator) take() (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for range a.high - a.low {
		port := a.next
		a.next++
		if a.next == a.high {
			a.next = a.low
		}
		if a.used[port] || !a.probe(port) {
			continue
		}
		a.used[port] = true
		return port, nil
	}
	return 0, fmt.Errorf("no port left in %d-%d (%d handed out)", a.low, a.high, len(a.used))
}

// bindable reports whether 127.0.0.1:port can be bound right now.
func bindable(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	return l.Close() == nil
}
func (h *harness) configure(profile string) {
	cfgPath := "../../configs/tiers/tier0-statistical.json"
	switch profile {
	case "foundation":
		cfgPath = "../../configs/tiers/tier0-foundation.json"
	case "neural":
		cfgPath = "../../configs/tiers/tier1-semantic.json"
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		h.t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(raw, &cfg); err != nil {
		h.t.Fatal(err)
	}
	port := freePort(h.t)
	h.httpURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	cfg["namespace"] = "setup03a"
	cfg["http_port"] = port
	cfg["metrics"] = map[string]any{"port": freePort(h.t)}
	cfg["websocket_bind"] = fmt.Sprintf("127.0.0.1:%d", freePort(h.t))
	cfg["sources"] = []map[string]any{{"type": "ast", "path": h.source, "languages": []string{"go"}, "watch": true, "project": "setup03a", "version": "corpus-v1"}, {"type": "docs", "paths": []string{filepath.Join(h.source, "docs")}, "watch": true, "project": "setup03a-docs"}}
	cfg["source_roots"] = []string{h.source}
	if profile == "neural" {
		cfg["model_registry"].(map[string]any)["endpoints"].(map[string]any)["semembed"].(map[string]any)["url"] = os.Getenv("SETUP03A_PROVIDER")
	}
	h.result.Configuration = cfg
	raw, err = json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		h.t.Fatal(err)
	}
	h.configPath = filepath.Join(h.out, "semsource.json")
	h.save("semsource.json", raw)
}
func (h *harness) start() {
	h.t.Helper()
	h.starts++
	f, err := os.Create(filepath.Join(h.out, fmt.Sprintf("application-%d.log", h.starts)))
	if err != nil {
		h.t.Fatal(err)
	}
	h.log = f
	cmd := exec.Command(h.binary, "run", "--config", h.configPath, "--log-level", "debug", "--nats-url", h.natsURL)
	cmd.Dir = h.out
	cmd.Stdout = f
	cmd.Stderr = f
	if err = cmd.Start(); err != nil {
		if closeErr := f.Close(); closeErr != nil {
			h.t.Error(closeErr)
		}
		h.log = nil
		h.t.Fatal(err)
	}
	h.cmd = cmd
	h.done = make(chan error, 1)
	h.exited = make(chan struct{})
	h.exitErr = nil
	done, exited := h.done, h.exited
	go func() {
		waitErr := cmd.Wait()
		h.exitErr = waitErr
		close(exited)
		done <- waitErr
	}()
	h.t.Logf("application pid=%d container=%s evidence=%s", h.cmd.Process.Pid, h.container, h.out)
}
func (h *harness) stop(force bool) {
	if h.cmd == nil {
		return
	}
	cmd := h.cmd
	h.cmd = nil
	signal := os.Interrupt
	if force {
		signal = os.Kill
	}
	if err := cmd.Process.Signal(signal); err != nil && !errors.Is(err, os.ErrProcessDone) {
		h.t.Errorf("signal application: %v", err)
	}
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	select {
	case <-h.done:
	case <-timer.C:
		_ = cmd.Process.Kill()
		select {
		case <-h.done:
		case <-time.After(3 * time.Second):
			h.t.Error("application failed to join after kill")
		}
	}
	if h.log != nil {
		if err := h.log.Close(); err != nil {
			h.t.Error(err)
		}
		h.log = nil
	}
}
func (h *harness) checkedStop(name string, force bool) {
	h.t.Helper()
	if h.cmd == nil {
		h.check(name, time.Nanosecond, func() (any, error) {
			return nil, errors.New("no admitted child process to retire")
		})
		return
	}
	cmd := h.cmd
	result := processExit{PID: cmd.Process.Pid, Forced: force}
	h.stop(force)
	var stopErr error
	select {
	case <-h.exited:
		result.Observed = true
	default:
		stopErr = errors.New("child exit was not observed")
	}
	if stopErr == nil {
		if cmd.ProcessState == nil {
			stopErr = errors.New("child process state absent")
		} else {
			result.ExitCode = cmd.ProcessState.ExitCode()
			if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				result.Signal = status.Signal().String()
			}
			if force {
				if result.Signal != syscall.SIGKILL.String() {
					stopErr = fmt.Errorf("expected SIGKILL retirement, got %+v", result)
				}
			} else if h.exitErr != nil || result.ExitCode != 0 {
				stopErr = fmt.Errorf("graceful child retirement failed: %v (exit=%d)", h.exitErr, result.ExitCode)
			}
		}
	}
	o := observation{Name: name, Passed: stopErr == nil, Detail: result}
	if stopErr != nil {
		o.Error = stopErr.Error()
		h.t.Errorf("%s: %v", name, stopErr)
	} else {
		h.t.Logf("PASS %s", name)
	}
	h.result.Observations = append(h.result.Observations, o)
	if raw, err := json.MarshalIndent(h.result, "", "  "); err == nil {
		h.save("report.json", raw)
	}
}
func (h *harness) finish() {
	if h.cmd != nil {
		h.checkedStop("cleanup_checked_process_exit", false)
	}
	if h.nc != nil {
		h.nc.Close()
	}
	if h.container != "" {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		logs, err := exec.CommandContext(cleanupCtx, "docker", "logs", h.container).CombinedOutput()
		if err != nil {
			h.t.Errorf("capture broker logs: %v", err)
		}
		h.save("nats.log", logs)
		out, err := exec.CommandContext(cleanupCtx, "docker", "rm", "-f", h.container).CombinedOutput()
		if err != nil {
			h.t.Errorf("cleanup owned container %s: %v: %s", h.container, err, out)
		}
	}
	raw, err := json.MarshalIndent(h.result, "", "  ")
	if err != nil {
		h.t.Error(err)
		return
	}
	h.save("report.json", raw)
}
func (h *harness) save(name string, b []byte) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.out, name), b, 0644); err != nil {
		h.t.Error(err)
	}
}
func (h *harness) poll(timeout time.Duration, probe func() bool) bool {
	ctx, cancel := context.WithTimeout(h.ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if h.applicationExit() != nil {
			return false
		}
		if probe() {
			return h.applicationExit() == nil
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}
func (h *harness) check(name string, timeout time.Duration, probe func() (any, error)) bool {
	var detail any
	var err error
	ok := h.poll(timeout, func() bool { detail, err = probe(); return err == nil })
	if exitErr := h.applicationExit(); exitErr != nil {
		ok = false
		err = exitErr
	}
	o := observation{Name: name, Passed: ok, Detail: detail}
	if err != nil {
		o.Error = err.Error()
	}
	h.result.Observations = append(h.result.Observations, o)
	if !ok {
		h.t.Errorf("%s: %v", name, err)
	} else {
		h.t.Logf("PASS %s", name)
	}
	raw, e := json.MarshalIndent(h.result, "", "  ")
	if e == nil {
		h.save("report.json", raw)
	}
	return ok
}
func (h *harness) rpc(subject string, input any) ([]byte, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
	defer cancel()
	msg, err := h.nc.RequestWithContext(ctx, subject, raw)
	if err != nil {
		return nil, err
	}
	var status struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(msg.Data, &status) == nil && status.Error != nil {
		return msg.Data, fmt.Errorf("RPC %s: %s", subject, msg.Data)
	}
	return msg.Data, nil
}
func (h *harness) entity(id string) (exact, error) {
	var e exact
	raw, err := h.rpc("graph.query.entity", map[string]any{"id": id})
	if err != nil {
		return e, err
	}
	if err = json.Unmarshal(raw, &e); err != nil {
		return e, err
	}
	if e.Revision == 0 && e.LegacyRevision != 0 {
		e.Revision = e.LegacyRevision
	}
	if e.Entity == nil || e.Entity.ID != id || e.Revision == 0 {
		return e, fmt.Errorf("missing exact entity/revision: %s", raw)
	}
	return e, nil
}

// ownerOf reads the lifecycle owner fact a source stamped on id.
func (h *harness) ownerOf(id string) (string, error) {
	e, err := h.entity(id)
	if err != nil {
		return "", err
	}
	owner, _ := value(e, "source.lifecycle.owner").(string)
	if owner == "" {
		return "", fmt.Errorf("entity %s carries no source.lifecycle.owner", id)
	}
	return owner, nil
}

func value(e exact, predicate string) any {
	if e.Entity != nil {
		for _, tr := range e.Entity.Triples {
			if tr.Predicate == predicate {
				return tr.Object
			}
		}
	}
	return nil
}
func values(e exact, predicate string) []string {
	var result []string
	if e.Entity != nil {
		for _, tr := range e.Entity.Triples {
			if tr.Predicate == predicate {
				result = append(result, fmt.Sprint(tr.Object))
			}
		}
	}
	sort.Strings(result)
	return result
}
func (h *harness) fuse(lens, verb, query string, limit int) (fused, error) {
	return h.fuseWithin(lens, verb, query, limit, 5*time.Second)
}

// fuseWithin is fuse with the caller's request deadline.
func (h *harness) fuseWithin(lens, verb, query string, limit int, timeout time.Duration) (fused, error) {
	var result fused
	raw, err := json.Marshal(map[string]any{"query": query, "want": []string{"body", "relations"}, "budget": map[string]any{"max_nodes": limit}, "include_scores": true})
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(h.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.httpURL+"/"+lens+"-context/"+verb, bytes.NewReader(raw))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return result, err
	}
	if resp.StatusCode != 200 {
		return result, fmt.Errorf("HTTP %d: %s", resp.StatusCode, body)
	}
	if err = json.Unmarshal(body, &result); err != nil {
		return result, err
	}
	if result.Deferred || len(result.Unhydrated) > 0 {
		return result, errors.New("query deferred or partially hydrated")
	}
	return result, nil
}
func (h *harness) resolveIdentity() {
	if os.Getenv("SETUP03A_IDENTITY") != "governed" {
		return
	}
	h.check("governed_identity_authority", 30*time.Second, func() (any, error) {
		raw, err := h.rpc("graph.query.byName", map[string]any{"name": "Run", "limit": 10})
		if err != nil {
			return nil, err
		}
		var response struct {
			Data struct {
				Matches []struct {
					ID string `json:"entity_id"`
				} `json:"matches"`
			} `json:"data"`
		}
		if err = json.Unmarshal(raw, &response); err != nil {
			return nil, err
		}
		if len(response.Data.Matches) != 1 {
			return json.RawMessage(raw), errors.New("expected one Run anchor")
		}
		parts := strings.Split(response.Data.Matches[0].ID, ".")
		if len(parts) != 6 || parts[0] != "setup03a" || parts[2] != "setup03a-corpus-v1" || parts[3] != "golang" || parts[4] != "function" || parts[5] != "alpha-greet-go-Run" {
			return json.RawMessage(raw), errors.New("identity violates pinned org/platform/system/domain/type/instance contract")
		}
		authority, authorityErr := h.platformIdentity()
		if authorityErr != nil {
			return json.RawMessage(raw), authorityErr
		}
		if authority["id"] != parts[1] || authority["org"] != "setup03a" || authority["stem"] != "semsource" {
			return authority, errors.New("observed platform differs from persisted platform_identity authority")
		}
		// Only the broker-authoritative platform is variable. Every other segment is
		// fixed by the versioned fixture; subsequent restart assertions reuse these IDs.
		for key, id := range h.ids {
			p := strings.Split(id, ".")
			h.ids[key] = strings.Join([]string{p[0], parts[1], p[3], p[2], p[4], p[5]}, ".")
		}
		return map[string]any{"platform": parts[1], "expected_entities": h.ids, "wire": json.RawMessage(raw)}, nil
	})
}
func (h *harness) structural(stage string, edited bool) {
	if os.Getenv("SETUP03A_IDENTITY") == "governed" {
		h.check(stage+"_persisted_authority", 10*time.Second, func() (any, error) {
			authority, err := h.platformIdentity()
			if err != nil {
				return authority, err
			}
			if authority["id"] != strings.Split(h.ids["run"], ".")[1] {
				return authority, errors.New("persisted authority changed")
			}
			return authority, nil
		})
	}
	for _, key := range []string{"run", "greet_alpha", "greet_beta", "farewell"} {
		key := key
		h.check(stage+"_entity_"+key, 20*time.Second, func() (any, error) { return h.entity(h.ids[key]) })
	}
	target := h.ids["greet_alpha"]
	body := "func Run() string { return Greet() }"
	if edited {
		target = h.ids["farewell"]
		body = "func Run() string { return Farewell() }"
	}
	h.check(stage+"_exact_relationship", 30*time.Second, func() (any, error) {
		e, err := h.entity(h.ids["run"])
		if err != nil {
			return e, err
		}
		calls := values(e, "code.relationship.calls")
		if len(calls) != 1 || calls[0] != target {
			return e, fmt.Errorf("calls=%v want exactly %s", calls, target)
		}
		return e, nil
	})
	h.check(stage+"_provenance", 20*time.Second, func() (any, error) {
		e, err := h.entity(h.ids["run"])
		if err != nil {
			return e, err
		}
		if value(e, "code.artifact.path") != "alpha/greet.go" || value(e, "code.artifact.project") != "setup03a" || value(e, "code.artifact.version") != "corpus-v1" {
			return e, errors.New("source path/project/revision mismatch")
		}
		return e, nil
	})
	h.check(stage+"_exact_content", 30*time.Second, func() (any, error) {
		f, err := h.fuse("code", "context", "Run", 10)
		if err != nil {
			return f, err
		}
		if len(f.Nodes) != 1 || f.Nodes[0].Handle != h.ids["run"] || f.Nodes[0].Body != body {
			return f, fmt.Errorf("expected one Run with exact body %q", body)
		}
		return f, nil
	})
}
func (h *harness) queries(stage string) {
	h.check(stage+"_duplicate_name_anchors", 30*time.Second, func() (any, error) {
		f, err := h.fuse("code", "context", "Greet", 10)
		if err != nil {
			return f, err
		}
		got := []string{}
		for _, n := range f.Nodes {
			got = append(got, n.Handle)
		}
		sort.Strings(got)
		want := []string{h.ids["greet_alpha"], h.ids["greet_beta"]}
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			return f, fmt.Errorf("anchors=%v want %v", got, want)
		}
		return f, nil
	})
	h.check(stage+"_exact_absence", 20*time.Second, func() (any, error) {
		f, err := h.fuse("code", "context", "AbsentQualificationSymbol", 10)
		if err != nil {
			return f, err
		}
		if len(f.Nodes) != 0 || len(f.Misses) == 0 || f.Deferred {
			return f, errors.New("absent fixture needs caught-up empty lookup with miss")
		}
		return f, nil
	})
	if h.result.Profile == "foundation" {
		h.check(stage+"_semantic_disabled_contract", 20*time.Second, func() (any, error) {
			ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
			defer cancel()
			capReq, err := http.NewRequestWithContext(ctx, http.MethodGet, h.httpURL+"/source-manifest/capabilities", nil)
			if err != nil {
				return nil, err
			}
			capResp, err := http.DefaultClient.Do(capReq)
			if err != nil {
				return nil, err
			}
			defer capResp.Body.Close()
			capBody, err := io.ReadAll(io.LimitReader(capResp.Body, 1<<20))
			if err != nil {
				return nil, err
			}
			var caps struct {
				Readiness struct {
					Overall         string `json:"overall"`
					StructuralIndex struct {
						Ready bool `json:"ready"`
					} `json:"structural_index"`
					SemanticIndex struct {
						Available bool   `json:"available"`
						Ready     bool   `json:"ready"`
						State     string `json:"state"`
						Reason    *struct {
							Code string `json:"code"`
						} `json:"reason"`
					} `json:"semantic_index"`
				} `json:"readiness"`
				Queries map[string]struct {
					Availability string `json:"availability"`
					Reason       *struct {
						Code string `json:"code"`
					} `json:"reason"`
				} `json:"queries"`
			}
			if err := json.Unmarshal(capBody, &caps); err != nil {
				return string(capBody), err
			}
			if caps.Readiness.Overall != "ready" || !caps.Readiness.StructuralIndex.Ready ||
				caps.Readiness.SemanticIndex.Available || caps.Readiness.SemanticIndex.Ready ||
				caps.Readiness.SemanticIndex.State != "disabled" ||
				caps.Readiness.SemanticIndex.Reason == nil || caps.Readiness.SemanticIndex.Reason.Code != "not_enabled" ||
				caps.Queries["code_search"].Availability != "unsupported" ||
				caps.Queries["code_search"].Reason == nil || caps.Queries["code_search"].Reason.Code != "not_enabled" ||
				caps.Queries["doc_context"].Availability != "partial" ||
				caps.Queries["doc_context"].Reason == nil || caps.Queries["doc_context"].Reason.Code != "not_enabled" {
				return json.RawMessage(capBody), errors.New("capabilities did not advertise disabled semantic_index / unsupported code_search / partial doc_context")
			}

			searchBody, err := json.Marshal(map[string]any{"query": "cobalt lantern routing"})
			if err != nil {
				return nil, err
			}
			searchReq, err := http.NewRequestWithContext(ctx, http.MethodPost, h.httpURL+"/code-context/search", bytes.NewReader(searchBody))
			if err != nil {
				return nil, err
			}
			searchReq.Header.Set("Content-Type", "application/json")
			searchResp, err := http.DefaultClient.Do(searchReq)
			if err != nil {
				return nil, err
			}
			defer searchResp.Body.Close()
			searchRaw, err := io.ReadAll(io.LimitReader(searchResp.Body, 1<<20))
			if err != nil {
				return nil, err
			}
			var errEnv struct {
				Error struct {
					Code      string `json:"code"`
					Class     string `json:"class"`
					Retryable bool   `json:"retryable"`
				} `json:"error"`
			}
			if err := json.Unmarshal(searchRaw, &errEnv); err != nil {
				return string(searchRaw), err
			}
			if searchResp.StatusCode != http.StatusNotImplemented || errEnv.Error.Code != "not_enabled" || errEnv.Error.Class != "invalid" || errEnv.Error.Retryable {
				return string(searchRaw), fmt.Errorf("expected 501 not_enabled invalid non-retryable, got status=%d body=%s", searchResp.StatusCode, searchRaw)
			}
			return map[string]any{
				"capabilities":  json.RawMessage(capBody),
				"search_status": searchResp.StatusCode,
				"search_error":  json.RawMessage(searchRaw),
			}, nil
		})
	} else {
		for _, lens := range []string{"code", "doc"} {
			lens := lens
			h.check(stage+"_"+lens+"_scope_before_limit", 45*time.Second, func() (any, error) {
				f, err := h.fuse(lens, "context", "cobalt lantern routing", 1)
				if err != nil {
					return f, err
				}
				if len(f.Nodes) != 1 {
					return f, fmt.Errorf("nodes=%d want 1", len(f.Nodes))
				}
				n := f.Nodes[0]
				if lens == "code" && (n.Body == "" || n.BodyReason != "") {
					return f, errors.New("missing body")
				}
				domain := ".golang."
				if lens == "doc" {
					domain = ".web."
				}
				if !strings.Contains(n.Handle, domain) {
					return f, fmt.Errorf("scope leak: %s", n.Handle)
				}
				return f, nil
			})
		}
	}
	h.check(stage+"_doc_exact_passage_content", 30*time.Second, func() (any, error) {
		docQuery := "cobalt lantern routing"
		parentQuery := ""
		if h.result.Profile == "foundation" {
			docQuery = "setup03a.semsource.web.setup03a-docs"
			parentQuery = "setup03a.semsource.web.setup03a-docs.doc.routing_2emd"
			if os.Getenv("SETUP03A_IDENTITY") == "governed" {
				platform := strings.Split(h.ids["run"], ".")[1]
				docQuery = "setup03a." + platform + ".setup03a-docs.web"
				parentQuery = docQuery + ".doc.routing_2emd"
			}
			parentFused, parentErr := h.fuse("doc", "context", parentQuery, 10)
			if parentErr != nil {
				return parentFused, parentErr
			}
			if len(parentFused.Nodes) != 1 || parentFused.Nodes[0].Handle != parentQuery || parentFused.Nodes[0].Body != "" || len(parentFused.Nodes[0].Relations["passage"]) != 1 {
				return parentFused, errors.New("parent document must have empty body and passage containment relation")
			}
		}
		f, err := h.fuse("doc", "context", docQuery, 10)
		if err != nil {
			return f, err
		}
		for _, n := range f.Nodes {
			if strings.Contains(n.Handle, ".chunk.") {
				expected, readErr := os.ReadFile(filepath.Join(h.source, "docs/routing.md"))
				if readErr != nil {
					return f, readErr
				}
				if n.Body != string(expected) {
					return f, errors.New("document passage is not byte-exact corpus content")
				}
				return f, nil
			}
		}
		return f, errors.New("no passage returned for exact corpus content")
	})
}
func (h *harness) lifecycle(stage string) {
	h.check(stage+"_lifecycle_pass", 20*time.Second, func() (any, error) {
		// The sweep names the AST root's owner, read off an entity that root
		// produced: a root judges only its own entities (#286).
		owner, err := h.ownerOf(h.ids["run"])
		if err != nil {
			return nil, err
		}
		raw, err := h.rpc("graph.lifecycle.run", map[string]any{"org": "setup03a", "systems": []string{"setup03a-corpus-v1"}, "root_path": h.source, "reason": "path_missing", "owner": owner})
		return json.RawMessage(raw), err
	})
}
func (h *harness) pendingBrokerRestart(edited []byte) {
	stream, err := h.js.Stream(h.ctx, "GRAPH")
	if err != nil {
		h.t.Error(err)
		return
	}
	info, err := stream.Info(h.ctx)
	if err != nil {
		h.t.Error(err)
		return
	}
	e, err := h.entity(h.ids["run"])
	if err != nil {
		h.t.Error(err)
		return
	}
	runEnvelopes := h.capturedFor(h.ids["run"])
	if len(runEnvelopes) == 0 {
		h.t.Error("no authentic Run envelope captured for pending-write probe")
		return
	}
	captured := runEnvelopes[len(runEnvelopes)-1]
	h.save("pending-authentic-envelope.json", captured.Data)
	if header, headerErr := json.MarshalIndent(captured.Header, "", "  "); headerErr == nil {
		h.save("pending-authentic-envelope-header.json", header)
	}
	if err = h.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		h.t.Error(err)
		return
	}
	// While every application worker is stopped, an authentic replay is accepted
	// by transport, but cannot advance authority/index state. The filesystem edit
	// is an independent changed source whose recovery requires re-ingestion.
	pending := bytes.Replace(edited, []byte("return Farewell()"), []byte("return Greet()"), 1)
	if err = os.WriteFile(filepath.Join(h.source, "alpha/greet.go"), pending, 0644); err != nil {
		h.t.Error(err)
		h.checkedStop("pending_broker_restart_forced_exit", true)
		return
	}
	// The replay carries the data, not the headers: its Nats-Msg-Id is still
	// inside GRAPH's duplicate window, so the server would answer a duplicate
	// PubAck and store nothing, and the probe needs the write accepted.
	ack, err := h.js.Publish(h.ctx, captured.Subject, captured.Data)
	if err != nil {
		h.t.Error(err)
		h.checkedStop("pending_broker_restart_forced_exit", true)
		return
	}
	kv, err := h.js.KeyValue(h.ctx, "ENTITY_STATES")
	var actualRevision uint64
	if err == nil {
		var entry jetstream.KeyValueEntry
		entry, err = kv.Get(h.ctx, h.ids["run"])
		if err == nil {
			actualRevision = entry.Revision()
		}
	}
	// beta.163 prefixes bucket names by org; discover only this private broker's
	// authority bucket, and retain the full bucket list as evidence.
	if err != nil {
		names := h.js.KeyValueStoreNames(h.ctx)
		for name := range names.Name() {
			if strings.HasSuffix(name, "ENTITY_STATES") {
				kv, err = h.js.KeyValue(h.ctx, name)
				if err == nil {
					entry, getErr := kv.Get(h.ctx, h.ids["run"])
					err = getErr
					if err == nil {
						actualRevision = entry.Revision()
						break
					}
				}
			}
		}
	}
	h.result.Observations = append(h.result.Observations, observation{Name: "accepted_unindexed_before_broker_restart", Passed: err == nil && actualRevision == e.Revision, Detail: map[string]any{"ack": ack, "storage": info.Config.Storage, "authority_before": e.Revision, "authority_after_ack": actualRevision}})
	if err != nil || actualRevision != e.Revision {
		h.t.Errorf("cannot prove pending unindexed work: %v before=%d after=%d", err, e.Revision, actualRevision)
	}
	h.checkedStop("pending_broker_restart_forced_exit", true)
	out, err := h.command("docker", "restart", "--time", "5", h.container)
	if err != nil {
		h.t.Errorf("persistent broker restart: %v: %s", err, out)
		return
	}
	h.connect()
	stream, err = h.js.Stream(h.ctx, "GRAPH")
	var pendingSurvived bool
	if err == nil {
		_, err = stream.GetMsg(h.ctx, ack.Sequence)
		pendingSurvived = err == nil
	}
	// GRAPH is file-backed by default (#395), so the published-but-unapplied
	// message must survive the broker restart.
	h.result.Observations = append(h.result.Observations, observation{Name: "durable_transport_survives_broker_restart", Passed: pendingSurvived, Detail: map[string]any{"pending_sequence": ack.Sequence, "survived": pendingSurvived, "observation_error": fmt.Sprint(err), "contract": "file-backed GRAPH keeps unapplied publications across a broker restart"}})
	if !pendingSurvived {
		h.t.Errorf("durable transport lost a pending publication across the broker restart: error=%v", err)
	}
	h.check("authority_survives_broker_restart_before_reingest", 10*time.Second, func() (any, error) {
		persisted, openErr := h.js.KeyValue(h.ctx, kv.Bucket())
		if openErr != nil {
			return nil, openErr
		}
		entry, getErr := persisted.Get(h.ctx, h.ids["run"])
		if getErr != nil {
			return nil, getErr
		}
		if entry.Revision() != actualRevision {
			return entry.Revision(), errors.New("authority revision changed across broker restart without application")
		}
		return map[string]any{"bucket": kv.Bucket(), "revision": entry.Revision(), "entity": json.RawMessage(entry.Value())}, nil
	})
	h.check("content_survives_broker_restart_before_reingest", 10*time.Second, func() (any, error) {
		store, openErr := h.js.ObjectStore(h.ctx, "CONTENT")
		if openErr != nil {
			return nil, openErr
		}
		body, getErr := store.GetBytes(h.ctx, fmt.Sprint(value(e, "code.body.key")))
		if getErr != nil {
			return nil, getErr
		}
		if string(body) != "func Run() string { return Farewell() }" {
			return string(body), errors.New("persisted content does not match pre-restart reference")
		}
		return string(body), nil
	})
	h.start()
	h.structural("broker_restart_reingested", false)
	h.captureRestartGuard()
}
func (h *harness) rpcCollision() {
	// The healthy explicit-subject composition must already have served exact
	// queries above. Widen only this private broker after all semantic checks.
	stream, err := h.js.Stream(h.ctx, "GRAPH")
	if err != nil {
		h.t.Error(err)
		return
	}
	info, err := stream.Info(h.ctx)
	if err != nil {
		h.t.Error(err)
		return
	}
	h.checkedStop("rpc_collision_checked_exit", false)
	info.Config.Subjects = []string{"graph.ingest.>"}
	if _, err = h.js.UpdateStream(h.ctx, info.Config); err != nil {
		h.t.Error(err)
		return
	}
	h.check("rpc_wildcard_collision_reproduced", 5*time.Second, func() (any, error) {
		raw, err := h.rpc("graph.ingest.query.entity", map[string]any{"id": h.ids["run"]})
		if err != nil {
			return nil, err
		}
		var ack struct {
			Stream string `json:"stream"`
			Seq    uint64 `json:"seq"`
		}
		if err = json.Unmarshal(raw, &ack); err != nil {
			return nil, err
		}
		if ack.Stream != "GRAPH" || ack.Seq == 0 {
			return json.RawMessage(raw), errors.New("wildcard did not return conflicting PubAck")
		}
		return json.RawMessage(raw), nil
	})
	h.check("rpc_wildcard_startup_refused", 15*time.Second, func() (any, error) {
		badCfg := make(map[string]any, len(h.result.Configuration)+1)
		for k, v := range h.result.Configuration {
			badCfg[k] = v
		}
		badCfg["streams"] = map[string]any{
			"GRAPH": map[string]any{
				"subjects": []string{"graph.ingest.>"},
			},
		}
		rawCfg, err := json.MarshalIndent(badCfg, "", "  ")
		if err != nil {
			return nil, err
		}
		badCfgPath := filepath.Join(h.out, "semsource-rpc-wildcard.json")
		if err := os.WriteFile(badCfgPath, rawCfg, 0644); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, h.binary, "run", "--config", badCfgPath, "--log-level", "debug", "--nats-url", h.natsURL)
		cmd.Dir = h.out
		out, runErr := cmd.CombinedOutput()
		h.save("application-rpc-wildcard-refused.log", out)
		if runErr == nil {
			return string(out), errors.New("expected startup refusal for reserved RPC wildcard capture, but process exited 0")
		}
		// The raw streams overrides are gone (#395), so the wildcard can no
		// longer reach SemEngine's reserved_subject_capture boot refusal: the
		// strict config decoder refuses the key before boot.
		if !bytes.Contains(out, []byte(`unknown field "streams"`)) {
			return string(out), fmt.Errorf("process exited (%v) without refusing the retired streams key: %s", runErr, out)
		}
		exitCode := -1
		if cmd.ProcessState != nil {
			exitCode = cmd.ProcessState.ExitCode()
		}
		return map[string]any{
			"exit_code": exitCode,
			"error":     runErr.Error(),
			"log":       string(out),
		}, nil
	})
}

// semanticStatus reads /source-manifest/status's embedding block, which at
// tier 1 folds graph-lexical's and graph-embedding's readiness.
func (h *harness) semanticStatus() (map[string]any, error) {
	ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.httpURL+"/source-manifest/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var status struct {
		Embedding map[string]any `json:"embedding"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&status); err != nil {
		return nil, err
	}
	return status.Embedding, nil
}

// semanticReady waits until the semantic index reports ready.
func (h *harness) semanticReady(name string, timeout time.Duration) bool {
	return h.check(name, timeout, func() (any, error) {
		embedding, err := h.semanticStatus()
		if err != nil {
			return embedding, err
		}
		if ready, _ := embedding["ready"].(bool); !ready {
			return embedding, errors.New("semantic index not ready")
		}
		return embedding, nil
	})
}

func (h *harness) providerMetrics(stage string) {
	endpoint := strings.TrimSuffix(os.Getenv("SETUP03A_PROVIDER"), "/v1") + "/metrics"
	h.check("provider_metrics_"+stage, 5*time.Second, func() (any, error) {
		ctx, cancel := context.WithTimeout(h.ctx, 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		h.save("provider-metrics-"+stage+".txt", raw)
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "semembed_requests_total ") {
				count, parseErr := strconv.ParseInt(strings.TrimPrefix(line, "semembed_requests_total "), 10, 64)
				return map[string]any{"endpoint": endpoint, "requests": count}, parseErr
			}
		}
		return string(raw), errors.New("semembed request counter missing")
	})
}

func (h *harness) platformIdentity() (map[string]string, error) {
	kv, err := h.js.KeyValue(h.ctx, "semengine_config_setup03a_semsource")
	if err != nil {
		return nil, err
	}
	entry, err := kv.Get(h.ctx, "platform_identity")
	if err != nil {
		return nil, err
	}
	var identity map[string]string
	err = json.Unmarshal(entry.Value(), &identity)
	return identity, err
}
func (h *harness) captureRestartGuard() {
	bucket, err := h.js.KeyValue(h.ctx, "GRAPH_INGEST_APPLIED_SEQ")
	if err != nil {
		return
	}
	entry, err := bucket.Get(h.ctx, h.ids["run"]+"/GRAPH")
	if err != nil || (len(entry.Value()) != 8 && len(entry.Value()) != 16) {
		return
	}
	stream, err := h.js.Stream(h.ctx, "GRAPH")
	if err != nil {
		return
	}
	info, err := stream.Info(h.ctx)
	if err != nil {
		return
	}
	// The stream sequence of a Run publication goes to its publisher's
	// PubAck, which a core subscription never sees, and GRAPH has removed
	// every applied message (#160). The evidence records the captured
	// envelopes and says the sequences are not recoverable.
	type envelopeEvidence struct {
		Connection int    `json:"connection"`
		MsgID      string `json:"nats_msg_id"`
		Bytes      int    `json:"bytes"`
		SHA256     string `json:"sha256"`
	}
	var envelopes []envelopeEvidence
	for _, envelope := range h.capturedFor(h.ids["run"]) {
		digest := sha256.Sum256(envelope.Data)
		envelopes = append(envelopes, envelopeEvidence{
			Connection: envelope.Connection,
			MsgID:      envelope.Header.Get(nats.MsgIdHdr),
			Bytes:      len(envelope.Data),
			SHA256:     hex.EncodeToString(digest[:]),
		})
	}
	var appliedGeneration, appliedSeq uint64
	if len(entry.Value()) == 16 {
		appliedGeneration = binary.BigEndian.Uint64(entry.Value()[:8])
		appliedSeq = binary.BigEndian.Uint64(entry.Value()[8:16])
	} else {
		appliedSeq = binary.BigEndian.Uint64(entry.Value())
	}
	raw, err := json.MarshalIndent(map[string]any{
		"guard_key":                      entry.Key(),
		"applied_generation":             appliedGeneration,
		"applied_sequence":               appliedSeq,
		"restarted_stream_last_sequence": info.State.LastSeq,
		"run_payload_envelopes":          envelopes,
		"run_payload_sequences":          nil,
		"run_payload_sequences_reason":   "not recoverable: GRAPH workqueue retention removes applied messages, and a core subscription does not see the PubAck sequence",
		"run_payload_envelopes_scope":    "application publications seen by the harness's core subscription on each connection; publications between a broker restart and the harness reconnecting are not captured, and the harness's own replay is excluded (NoEcho)",
	}, "", "  ")
	if err == nil {
		h.save("restart-guard.json", raw)
	}
}

// The closed exit channel publishes exitErr without consuming the join result;
// cleanup remains the sole owner of h.done and still joins every child.
func (h *harness) applicationExit() error {
	if h.cmd == nil || h.exited == nil {
		return nil
	}
	select {
	case <-h.exited:
		return fmt.Errorf("application pid %d exited before check completion: %v", h.cmd.Process.Pid, h.exitErr)
	default:
		return nil
	}
}
