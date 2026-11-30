package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestAPITokenGuard: with the token set, every path but the three exact probe
// paths needs `Authorization: Bearer <token>`, registered or not; with it
// empty nothing is refused (#504).
//
// spec: runtime-configuration / The API token guards every route on the shared HTTP server
func TestAPITokenGuard(t *testing.T) {
	const token = "probe-token"
	guarded := []string{"/code-context/search", "/source-manifest/sources", "/graph-gateway/graphql", "/not-a-route",
		"/healthz/x", "/source-manifest/health"}
	probes := []string{"/health", "/healthz", "/readyz"}

	type request struct {
		path, auth string
	}
	var refused, allowed []request
	for _, p := range guarded {
		refused = append(refused, request{p, ""}, request{p, "Bearer wrong"}, request{p, "Basic probe-token"},
			request{p, "probe-token"})
		allowed = append(allowed, request{p, "Bearer probe-token"})
	}
	for _, p := range probes {
		allowed = append(allowed, request{p, ""})
	}

	serve := func(tok string, req request) (*httptest.ResponseRecorder, bool) {
		reached := false
		inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reached = true
			w.WriteHeader(http.StatusTeapot)
		})
		r := httptest.NewRequest(http.MethodPost, req.path, nil)
		if req.auth != "" {
			r.Header.Set("Authorization", req.auth)
		}
		w := httptest.NewRecorder()
		apiTokenGuard(tok)(inner).ServeHTTP(w, r)
		return w, reached
	}

	for _, req := range refused {
		w, reached := serve(token, req)
		if reached {
			t.Errorf("%s with %q reached the handler", req.path, req.auth)
		}
		if w.Code != 401 {
			t.Errorf("%s with %q: status %d, want 401", req.path, req.auth, w.Code)
		}
		if got := w.Header().Get("WWW-Authenticate"); got != "Bearer" {
			t.Errorf("%s with %q: WWW-Authenticate %q, want \"Bearer\"", req.path, req.auth, got)
		}
	}
	for _, req := range allowed {
		if w, reached := serve(token, req); !reached || w.Code != 418 {
			t.Errorf("%s with %q: reached=%v status %d, want the handler's 418", req.path, req.auth, reached, w.Code)
		}
	}
	for _, req := range append(refused, allowed...) {
		if w, reached := serve("", req); !reached || w.Code != 418 {
			t.Errorf("no token, %s with %q: reached=%v status %d, want the handler's 418", req.path, req.auth, reached, w.Code)
		}
	}
}
