package audio_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	audiohandler "github.com/c360studio/semsource/handler/audio"
)

// An ID that does not fit even in its hashed form is refused: no entity and
// no blob, rather than a truncated ID that two paths could share, and exactly
// one counted refusal.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestAudioOverLongIDIsRefusedBeforeAnyWrite(t *testing.T) {
	// 141 bytes of org+platform (the authority budget) and an 80-byte system
	// leave 20 bytes for the instance; the encoded name needs 28 and the
	// hashed form 66.
	authority := entityid.Authority{Org: strings.Repeat("o", 70), Platform: strings.Repeat("p", 71)}
	root := filepath.Join(t.TempDir(), strings.Repeat("s", 80))
	writeBytes(t, filepath.Join(root, "a-very-long-cover-name.mp3"), []byte("bytes"))

	store := newMemStore()
	h := audiohandler.New(audiohandler.WithStore(store))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "audio", path: root}, authority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	if len(states) != 0 {
		t.Errorf("published %d states, want none", len(states))
	}
	if keys := storedKeys(t, store); len(keys) != 0 {
		t.Errorf("wrote blobs %v, want none", keys)
	}
	if got := h.RefusedCount(); got != 1 {
		t.Errorf("RefusedCount = %d, want 1", got)
	}
}
