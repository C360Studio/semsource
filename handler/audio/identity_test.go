package audio_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/handler"
	audiohandler "github.com/c360studio/semsource/handler/audio"
	source "github.com/c360studio/semsource/source/vocabulary"
)

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func objectOf(state *handler.EntityState, predicate string) any {
	for _, tr := range state.Triples {
		if tr.Predicate == predicate {
			return tr.Object
		}
	}
	return nil
}

func storedKeys(t *testing.T, s *memStore) []string {
	t.Helper()
	keys, err := s.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	return keys
}

// The instance is EncodeInstance("clips/a.mp3"): '/' is _2f and '.' is _2e;
// the system is the root's base name, "sounds". A blob key is
// audio/<SHA-256 of the entity ID>/<suffix>; the digests are
// `printf %s <ID> | shasum -a 256`. Sorted, B precedes A.
const (
	audioIDA  = "acme.test-platform.sounds.media.audio.clips_2fa_2emp3"
	audioIDB  = "acme.test-platform.sounds.media.audio.clips_2fb_2emp3"
	audioKeyA = "audio/ee4c2242d574b65c86cd5fc295b566fb230c7a009e8bd07dfaeee1695cac6a76/original"
	audioKeyB = "audio/d937364bccdf6a2e27809c89409521a4b29f21d01391f62162b8485ae1d6b053/original"
)

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestAudioIdentityIsTheRootRelativePath(t *testing.T) {
	ingest := func(t *testing.T, root string, store *memStore) map[string]*handler.EntityState {
		t.Helper()
		h := audiohandler.New(audiohandler.WithStore(store))
		states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "audio", path: root}, testAuthority("acme"))
		if err != nil {
			t.Fatalf("IngestEntityStates: %v", err)
		}
		out := map[string]*handler.EntityState{}
		for _, s := range states {
			out[s.ID] = s
		}
		return out
	}

	t.Run("distinct files have distinct IDs and blob keys", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "sounds")
		writeBytes(t, filepath.Join(root, "clips", "a.mp3"), []byte("first clip"))
		writeBytes(t, filepath.Join(root, "clips", "b.mp3"), []byte("second clip"))
		store := newMemStore()
		got := ingest(t, root, store)
		for id, key := range map[string]string{audioIDA: audioKeyA, audioIDB: audioKeyB} {
			if got[id] == nil {
				t.Fatalf("no entity %s in %d", id, len(got))
			}
			if ref := objectOf(got[id], source.MediaStorageRef); ref != key {
				t.Errorf("%s storage_ref = %v, want %s", id, ref, key)
			}
		}
		if keys, want := storedKeys(t, store), []string{audioKeyB, audioKeyA}; !slices.Equal(keys, want) {
			t.Errorf("stored keys = %v, want %v", keys, want)
		}
	})

	t.Run("identical bytes at two paths are two entities", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "sounds")
		writeBytes(t, filepath.Join(root, "clips", "a.mp3"), []byte("same"))
		writeBytes(t, filepath.Join(root, "clips", "b.mp3"), []byte("same"))
		store := newMemStore()
		if got := ingest(t, root, store); len(got) != 2 || got[audioIDA] == nil || got[audioIDB] == nil {
			t.Fatalf("got %d entities, want %s and %s", len(got), audioIDA, audioIDB)
		}
		if keys, want := storedKeys(t, store), []string{audioKeyB, audioKeyA}; !slices.Equal(keys, want) {
			t.Errorf("stored keys = %v, want %v", keys, want)
		}
	})

	t.Run("an edit keeps the ID and records the new hash", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "sounds")
		path := filepath.Join(root, "clips", "a.mp3")
		writeBytes(t, path, []byte("before"))
		ingest(t, root, newMemStore())
		edited := []byte("after")
		writeBytes(t, path, edited)
		got := ingest(t, root, newMemStore())
		if len(got) != 1 || got[audioIDA] == nil {
			t.Fatalf("got %d entities, want exactly %s", len(got), audioIDA)
		}
		sum := sha256.Sum256(edited)
		if h := objectOf(got[audioIDA], source.MediaFileHash); h != hex.EncodeToString(sum[:]) {
			t.Errorf("file hash = %v, want the edited bytes' hash", h)
		}
	})
}

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestAudioHandlerRefusesTwoRootsWithOneSystem(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "a", "sounds")
	rootB := filepath.Join(base, "b", "sounds")
	writeBytes(t, filepath.Join(rootA, "theme.mp3"), []byte("theme from a"))
	writeBytes(t, filepath.Join(rootB, "theme.mp3"), []byte("theme from b"))
	cfg := sourceConfig{typ: "audio", paths: []string{rootA, rootB}, watch: true}

	store := newMemStore()
	h := audiohandler.New(audiohandler.WithStore(store), audiohandler.WithAuthority(testAuthority("acme")))
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	if err == nil || !strings.Contains(err.Error(), rootA) || !strings.Contains(err.Error(), rootB) {
		t.Errorf("IngestEntityStates err = %v, want a refusal naming both roots", err)
	}
	if len(states) != 0 {
		t.Errorf("IngestEntityStates returned %d states", len(states))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if ch, err := h.Watch(ctx, cfg); err == nil || ch != nil {
		t.Errorf("Watch = (%v, %v), want a refusal", ch, err)
	}
	if keys := storedKeys(t, store); len(keys) != 0 {
		t.Errorf("refused roots wrote blobs %v", keys)
	}
}
