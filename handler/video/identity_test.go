package video_test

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
	videohandler "github.com/c360studio/semsource/handler/video"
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

// The instance is EncodeInstance("v/a.mp4"): '/' is _2f and '.' is _2e; the
// system is the root's base name, "clips". The files are not decodable video,
// so extraction yields no keyframes and only the video entities remain. A blob
// key is videos/<SHA-256 of the entity ID>/<suffix>; the digests are
// `printf %s <ID> | shasum -a 256`. Sorted, B precedes A.
const (
	videoIDA  = "acme.test-platform.clips.media.video.v_2fa_2emp4"
	videoIDB  = "acme.test-platform.clips.media.video.v_2fb_2emp4"
	videoKeyA = "videos/a15c375c1343701c40d86b115d24e7967daf8ab2cf7ce34edcc1157c72df1e2b/original"
	videoKeyB = "videos/4068d4365c56cecc788d0611f693f62d82e4b2385932519746e4606314da01c2/original"
)

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestVideoIdentityIsTheRootRelativePath(t *testing.T) {
	ingest := func(t *testing.T, root string, store *memStore) map[string]*handler.EntityState {
		t.Helper()
		h := videohandler.New(videohandler.WithStore(store))
		states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "video", path: root}, testAuthority("acme"))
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
		root := filepath.Join(t.TempDir(), "clips")
		writeBytes(t, filepath.Join(root, "v", "a.mp4"), []byte("first video"))
		writeBytes(t, filepath.Join(root, "v", "b.mp4"), []byte("second video"))
		store := newMemStore()
		got := ingest(t, root, store)
		for id, key := range map[string]string{videoIDA: videoKeyA, videoIDB: videoKeyB} {
			if got[id] == nil {
				t.Fatalf("no entity %s in %d", id, len(got))
			}
			if ref := objectOf(got[id], source.MediaStorageRef); ref != key {
				t.Errorf("%s storage_ref = %v, want %s", id, ref, key)
			}
		}
		if keys, want := storedKeys(t, store), []string{videoKeyB, videoKeyA}; !slices.Equal(keys, want) {
			t.Errorf("stored keys = %v, want %v", keys, want)
		}
	})

	t.Run("identical bytes at two paths are two entities", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "clips")
		writeBytes(t, filepath.Join(root, "v", "a.mp4"), []byte("same"))
		writeBytes(t, filepath.Join(root, "v", "b.mp4"), []byte("same"))
		store := newMemStore()
		if got := ingest(t, root, store); len(got) != 2 || got[videoIDA] == nil || got[videoIDB] == nil {
			t.Fatalf("got %d entities, want %s and %s", len(got), videoIDA, videoIDB)
		}
		if keys, want := storedKeys(t, store), []string{videoKeyB, videoKeyA}; !slices.Equal(keys, want) {
			t.Errorf("stored keys = %v, want %v", keys, want)
		}
	})

	t.Run("an edit keeps the ID and records the new hash", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "clips")
		path := filepath.Join(root, "v", "a.mp4")
		writeBytes(t, path, []byte("before"))
		ingest(t, root, newMemStore())
		edited := []byte("after")
		writeBytes(t, path, edited)
		got := ingest(t, root, newMemStore())
		if len(got) != 1 || got[videoIDA] == nil {
			t.Fatalf("got %d entities, want exactly %s", len(got), videoIDA)
		}
		sum := sha256.Sum256(edited)
		if h := objectOf(got[videoIDA], source.MediaFileHash); h != hex.EncodeToString(sum[:]) {
			t.Errorf("file hash = %v, want the edited bytes' hash", h)
		}
	})
}

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestVideoHandlerRefusesTwoRootsWithOneSystem(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "a", "clips")
	rootB := filepath.Join(base, "b", "clips")
	writeBytes(t, filepath.Join(rootA, "intro.mp4"), []byte("intro from a"))
	writeBytes(t, filepath.Join(rootB, "intro.mp4"), []byte("intro from b"))
	cfg := sourceConfig{typ: "video", paths: []string{rootA, rootB}, watch: true}

	store := newMemStore()
	h := videohandler.New(videohandler.WithStore(store), videohandler.WithAuthority(testAuthority("acme")))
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
