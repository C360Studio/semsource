//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/nats-io/nats.go"
)

// TestIntegrationWebSocketFactoryHoldsOutputsWhileTheTokenIsSet: every output
// the registered websocket factory builds binds no port and opens no
// subscription while SEMSOURCE_API_TOKEN is set, logs one warning naming the
// token, and is not failed; with the token empty the same configuration binds
// and subscribes (#504, D2).
//
// spec: runtime-configuration / The entity WebSocket export does not run unguarded
func TestIntegrationWebSocketFactoryHoldsOutputsWhileTheTokenIsSet(t *testing.T) {
	broker := natstest.New(t, natstest.WithJetStream())
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	raw, err := nats.Connect(broker.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	// The production configuration, bound to a test port.
	appliedState := func(port int) json.RawMessage {
		cc, err := websocketComponentConfig(&config.Config{WebSocketBind: fmt.Sprintf("127.0.0.1:%d", port)})
		if err != nil {
			t.Fatal(err)
		}
		return cc.Config
	}
	subject := func(port int, subj string) json.RawMessage {
		cfg, err := json.Marshal(map[string]any{"ports": map[string]any{
			"inputs": []component.PortDefinition{{Name: "events", Config: component.NATSPort{Subject: subj}}},
			"outputs": []component.PortDefinition{{Name: "websocket_server",
				Config: component.NetworkPort{Protocol: "http", Host: "127.0.0.1", Port: port}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	t.Run("token set: applied state", func(t *testing.T) {
		port := freeTCPPort(t)
		out, logs := startWebSocketOutput(ctx, t, broker.Client, "probe-token", appliedState(port))
		if !portIsFree(port) {
			t.Fatalf("port %d is bound while the token is set", port)
		}
		var warnings []slog.Record
		logs.mu.Lock()
		defer logs.mu.Unlock()
		for _, rec := range logs.records {
			if rec.Level == slog.LevelWarn && strings.Contains(rec.Message, "SEMSOURCE_API_TOKEN") {
				warnings = append(warnings, rec)
			}
		}
		if len(warnings) != 1 {
			t.Fatalf("got %d warnings naming SEMSOURCE_API_TOKEN, want 1: %+v", len(warnings), logs.records)
		}
		if h := out.Health(); !h.Healthy {
			t.Fatalf("health = %+v, want healthy", h)
		}
	})

	t.Run("token set: subject", func(t *testing.T) {
		startWebSocketOutput(ctx, t, broker.Client, "probe-token", subject(freeTCPPort(t), "probe.held"))
		if _, err := raw.Request("probe.held", nil, 2*time.Second); !errors.Is(err, nats.ErrNoResponders) {
			t.Fatalf("request to the held output's subject: %v, want no responders (no subscription)", err)
		}
	})

	t.Run("token empty: applied state binds", func(t *testing.T) {
		port := freeTCPPort(t)
		startWebSocketOutput(ctx, t, broker.Client, "", appliedState(port))
		if portIsFree(port) {
			t.Fatalf("port %d is free with the token empty, want the export bound", port)
		}
	})

	t.Run("token empty: subject subscribes", func(t *testing.T) {
		startWebSocketOutput(ctx, t, broker.Client, "", subject(freeTCPPort(t), "probe.live"))
		// The output never replies, so a request times out once its
		// subscription has reached the server and has no responders before.
		deadline := time.Now().Add(10 * time.Second)
		for {
			_, err := raw.Request("probe.live", nil, 200*time.Millisecond)
			if errors.Is(err, nats.ErrTimeout) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("request to the live output's subject: %v, want a timeout (a subscriber that does not reply)", err)
			}
		}
	})
}

// startWebSocketOutput registers the composition's factories with token,
// builds one output from the websocket factory as the component manager does,
// starts it and stops it at cleanup.
func startWebSocketOutput(ctx context.Context, t *testing.T, nc *natsclient.Client, token string, cfg json.RawMessage) (component.LifecycleComponent, *recordedLogs) {
	t.Helper()
	registry := component.NewRegistry()
	if err := registerComponentFactories(registry, componentWiring{APIToken: token}); err != nil {
		t.Fatal(err)
	}
	logs := &recordedLogs{}
	built, err := registry.CreateComponent("websocket-output",
		types.ComponentConfig{Name: "websocket", Type: types.ComponentTypeOutput, Enabled: true, Config: cfg},
		component.Dependencies{NATSClient: nc, Logger: slog.New(logs)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := component.AsLifecycleComponent(built)
	if !ok {
		t.Fatal("the websocket output is not a lifecycle component")
	}
	if err := out.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := out.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := out.Stop(stopCtx); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	return out, logs
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// portIsFree reports whether a listener can bind the port, so nothing else
// holds it.
func portIsFree(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}
