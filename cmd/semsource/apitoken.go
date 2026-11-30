package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/output/websocket"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
)

// apiTokenEnv names the shared bearer token. It is read from the environment
// only, so it never lands in the config KV.
const apiTokenEnv = "SEMSOURCE_API_TOKEN"

// probePaths answer without the token: SemEngine's health, liveness and
// readiness probes, matched exactly (#504).
var probePaths = map[string]bool{"/health": true, "/healthz": true, "/readyz": true}

// apiTokenGuard is the one rule for the token on the shared HTTP server
// (#504). It wraps the listener before routing, so a route any component
// registers, now or later, needs the token without a check of its own. An
// empty token guards nothing.
func apiTokenGuard(token string) service.HTTPMiddleware {
	return func(next http.Handler) http.Handler {
		if token == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if probePaths[r.URL.Path] || bearerMatches(r, token) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		})
	}
}

func bearerMatches(r *http.Request, token string) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// heldWebSocketMessage is logged once per WebSocket output that the token
// keeps from starting.
const heldWebSocketMessage = "WebSocket export is off: SEMSOURCE_API_TOKEN is set and the WebSocket output cannot check it"

// registerWebSocketFactory registers SemEngine's websocket output factory.
// With the token set, every output it builds — from the file, from retained
// configuration, or on a subject — is held: built and validated by the real
// factory, declaring the same ports, but never started (#504, D2).
//
// shortcut: the export is off rather than authenticated because the output has
// no auth seam; wire the token into it once C360Studio/semengine#822 lands.
func registerWebSocketFactory(registry *component.Registry, token string) error {
	if token == "" {
		return websocket.Register(registry)
	}
	// The real factory is reachable only through a registry, so a private one
	// builds each output; its admission repeats the port parity check.
	private := component.NewRegistry()
	if err := websocket.Register(private); err != nil {
		return err
	}
	registration, ok := private.ListFactories()["websocket"]
	if !ok {
		return fmt.Errorf("websocket output factory not registered under %q", "websocket")
	}
	var built atomic.Uint64
	registration.Factory = func(raw json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
		inner, err := private.CreateComponent(fmt.Sprintf("held-websocket-%d", built.Add(1)),
			types.ComponentConfig{Name: registration.Name, Type: registration.Type, Enabled: true, Config: raw}, deps, nil)
		if err != nil {
			return nil, err
		}
		return &heldWebSocket{Discoverable: inner, logger: deps.GetLogger()}, nil
	}
	return registry.Register(*registration)
}

// heldWebSocket reports the real output's ports and flow but never starts it,
// so it binds no listener and opens no subscription or watch.
type heldWebSocket struct {
	component.Discoverable
	logger *slog.Logger
}

func (h *heldWebSocket) Initialize() error { return nil }

func (h *heldWebSocket) Start(context.Context) error {
	h.logger.Warn(heldWebSocketMessage, "env", apiTokenEnv)
	return nil
}

func (h *heldWebSocket) Stop(context.Context) error { return nil }

func (h *heldWebSocket) Health() component.HealthStatus {
	return component.HealthStatus{Healthy: true, Status: "disabled: " + apiTokenEnv + " is set"}
}
