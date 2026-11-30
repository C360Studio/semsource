package sourcemanifest

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/testutil"
)

// countingStore is a stubStore that counts component writes.
type countingStore struct {
	stubStore
	puts int
}

func (s *countingStore) PutComponentToKV(_ context.Context, _ string, _ types.ComponentConfig) error {
	s.puts++
	return nil
}

// TestHandleAddHTTP_RefusesAGitURLInARefusedForm: a git source whose URL has
// no scheme is refused over HTTP with 400 and VALIDATION_FAILED; nothing is
// written and no git process starts.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestHandleAddHTTP_RefusesAGitURLInARefusedForm(t *testing.T) {
	record := testutil.StubGit(t)
	store := &countingStore{}
	cfg := stubIngestCfg()
	cfg.Store = store
	mux := newHTTPComponent(t, cfg, nil)

	req := AddRequest{Source: config.SourceEntry{Type: "git", URL: "example.com/acme/widgets"}}
	rec := doJSON(t, mux, http.MethodPost, "/source-manifest/sources", req, nil)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	var reply AddReply
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	if reply.Error == nil || reply.Error.Code != "VALIDATION_FAILED" {
		t.Fatalf("reply error = %+v, want code VALIDATION_FAILED", reply.Error)
	}
	if store.puts != 0 {
		t.Fatalf("a refused add wrote %d component configurations", store.puts)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Fatalf("git was run for a refused URL (record stat: %v)", err)
	}
}
