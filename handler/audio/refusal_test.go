package audio_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	audiohandler "github.com/c360studio/semsource/handler/audio"
)

// Under the widest authority Validate accepts and an 80-byte system, a name
// too long to encode is published under its hashed instance, with its blob
// written and no refusal counted: the hashed form always fits (#516).
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestAudioLongNameUnderTheWidestAuthorityIsHashedNotRefused(t *testing.T) {
	authority := entityid.Authority{Org: strings.Repeat("o", entityid.MaxOrgLen), Platform: strings.Repeat("p", entityid.MaxAuthorityPairLen-entityid.MaxOrgLen)}
	root := filepath.Join(t.TempDir(), strings.Repeat("s", 80))
	writeBytes(t, filepath.Join(root, strings.Repeat("x", 100)+".mp3"), []byte("bytes"))

	store := newMemStore()
	h := audiohandler.New(audiohandler.WithStore(store))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "audio", path: root}, authority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	if len(states) != 1 {
		t.Fatalf("published %d states, want one audio", len(states))
	}
	if id := states[0].ID; len(id) > 256 || !strings.Contains(id, ".media.audio.0h") {
		t.Errorf("id %q (len %d), want the hashed form within 256 bytes", id, len(id))
	}
	if keys := storedKeys(t, store); len(keys) != 1 {
		t.Errorf("blobs %v, want the one original", keys)
	}
	if got := h.RefusedCount(); got != 0 {
		t.Errorf("RefusedCount = %d, want 0", got)
	}
}
