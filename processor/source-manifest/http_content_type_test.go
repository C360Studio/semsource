package sourcemanifest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestHandleAddHTTP_RequiresAJSONContentType: the add route refuses a body
// that does not declare JSON with 415, before decoding and with nothing
// written; media-type parameters are ignored; authentication is still checked
// first.
//
// spec: source-lifecycle / HTTP source registration requires a JSON content type
func TestHandleAddHTTP_RequiresAJSONContentType(t *testing.T) {
	const body = `{"source":{"type":"git","url":"https://example.com/x.git","branch":"main"}}`
	post := func(mux *http.ServeMux, header map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/source-manifest/sources", strings.NewReader(body))
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	for _, tc := range []struct {
		name   string
		header map[string]string
	}{
		{"no content type", nil},
		{"text/plain", map[string]string{"Content-Type": "text/plain"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &countingStore{}
			cfg := stubIngestCfg()
			cfg.Store = store
			rec := post(newHTTPComponent(t, cfg, nil), tc.header)
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("status = %d, want 415; body=%s", rec.Code, rec.Body.String())
			}
			var reply AddReply
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatalf("decode reply: %v", err)
			}
			if reply.Error == nil || reply.Error.Message != "Content-Type must be application/json" {
				t.Fatalf("reply error = %+v, want message %q", reply.Error, "Content-Type must be application/json")
			}
			if store.puts != 0 {
				t.Fatalf("a refused add wrote %d component configurations", store.puts)
			}
		})
	}

	t.Run("json with a charset parameter", func(t *testing.T) {
		rec := post(newHTTPComponent(t, stubIngestCfg(), nil), map[string]string{"Content-Type": "application/json; charset=utf-8"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var reply AddReply
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
			t.Fatalf("decode reply: %v", err)
		}
		if len(reply.Components) != 1 || reply.Components[0].InstanceName != "git-source-example-com-x" {
			t.Fatalf("components = %+v, want the one git-source-example-com-x", reply.Components)
		}
	})

	t.Run("unauthenticated without a content type", func(t *testing.T) {
		cfg := stubIngestCfg()
		cfg.APIToken = "s3cret"
		if rec := post(newHTTPComponent(t, cfg, nil), nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})
}
