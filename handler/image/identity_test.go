package image_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	imagehandler "github.com/c360studio/semsource/handler/image"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// photosRoot makes a root whose base name, and so whose system, is "photos".
func photosRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "photos")
	if err := os.MkdirAll(filepath.Join(root, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// objectOf returns the object of the first triple with predicate, or nil.
func objectOf(state *handler.EntityState, predicate string) any {
	for _, tr := range state.Triples {
		if tr.Predicate == predicate {
			return tr.Object
		}
	}
	return nil
}

func byID(states []*handler.EntityState) map[string]*handler.EntityState {
	out := make(map[string]*handler.EntityState, len(states))
	for _, s := range states {
		out[s.ID] = s
	}
	return out
}

// The instance is EncodeInstance("img/a.png"): '/' is _2f and '.' is _2e.
// A blob key is images/<SHA-256 of the entity ID>/<suffix>; the digests are
// `printf %s <ID> | shasum -a 256`. Sorted, keyB precedes keyA.
const (
	idA  = "acme.test-platform.photos.media.image.img_2fa_2epng"
	idB  = "acme.test-platform.photos.media.image.img_2fb_2epng"
	keyA = "images/e279a0aaf6cda990817c99f78fa28dd45a544ed29f339df7dc21bb7e7494e96e/original"
	keyB = "images/a29a9fd83239b5d33311ab4a86c069df864489b0b2bd38a6b767da686c598dd3/original"
)

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestImageDistinctFilesHaveDistinctIDsAndBlobKeys(t *testing.T) {
	root := photosRoot(t)
	writeBytes(t, filepath.Join(root, "img", "a.png"), []byte("first image bytes"))
	writeBytes(t, filepath.Join(root, "img", "b.png"), []byte("second image bytes"))

	store := newMemStore()
	h := imagehandler.New(imagehandler.WithStore(store))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "image", path: root}, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	got := byID(states)
	for id, key := range map[string]string{idA: keyA, idB: keyB} {
		s, ok := got[id]
		if !ok {
			t.Fatalf("no entity %s; got %v", id, slices.Collect(maps.Keys(got)))
		}
		if ref := objectOf(s, source.MediaStorageRef); ref != key {
			t.Errorf("%s storage_ref = %v, want %s", id, ref, key)
		}
	}
	keys := store.keys()
	slices.Sort(keys)
	if want := []string{keyB, keyA}; !slices.Equal(keys, want) {
		t.Errorf("stored keys = %v, want %v", keys, want)
	}
}

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestImageEditKeepsOneEntityWithTheNewHash(t *testing.T) {
	root := photosRoot(t)
	path := filepath.Join(root, "img", "a.png")
	writeBytes(t, path, []byte("before edit"))
	h := imagehandler.New()
	cfg := sourceConfig{typ: "image", path: root}
	if _, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme")); err != nil {
		t.Fatal(err)
	}

	edited := []byte("after edit")
	writeBytes(t, path, edited)
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].ID != idA {
		t.Fatalf("states = %v, want exactly %s", idsOf(states), idA)
	}
	sum := sha256.Sum256(edited)
	if h := objectOf(states[0], source.MediaFileHash); h != hex.EncodeToString(sum[:]) {
		t.Errorf("file hash = %v, want the edited bytes' hash", h)
	}
}

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestImageIdenticalBytesAtTwoPathsAreTwoEntities(t *testing.T) {
	root := photosRoot(t)
	same := []byte("identical bytes")
	writeBytes(t, filepath.Join(root, "img", "a.png"), same)
	writeBytes(t, filepath.Join(root, "img", "b.png"), same)

	store := newMemStore()
	h := imagehandler.New(imagehandler.WithStore(store))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "image", path: root}, testAuthority("acme"))
	if err != nil {
		t.Fatal(err)
	}
	got := byID(states)
	if len(got) != 2 || got[idA] == nil || got[idB] == nil {
		t.Fatalf("entities = %v, want %s and %s", idsOf(states), idA, idB)
	}
	if p := objectOf(got[idA], source.MediaFilePath); p != filepath.Join("img", "a.png") {
		t.Errorf("a's file path = %v", p)
	}
	if p := objectOf(got[idB], source.MediaFilePath); p != filepath.Join("img", "b.png") {
		t.Errorf("b's file path = %v", p)
	}
	keys := store.keys()
	slices.Sort(keys)
	if want := []string{keyB, keyA}; !slices.Equal(keys, want) {
		t.Errorf("stored keys = %v, want %v", keys, want)
	}
}

// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestImageHandlerRefusesTwoRootsWithOneSystem(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "a", "photos")
	rootB := filepath.Join(base, "b", "photos")
	writeBytes(t, filepath.Join(rootA, "cover.png"), []byte("cover from a"))
	writeBytes(t, filepath.Join(rootB, "cover.png"), []byte("cover from b"))
	cfg := sourceConfig{typ: "image", paths: []string{rootA, rootB}, watch: true}

	store := newMemStore()
	h := imagehandler.New(imagehandler.WithStore(store), imagehandler.WithAuthority(testAuthority("acme")))
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	assertNamesBoth(t, "IngestEntityStates", err, rootA, rootB)
	if len(states) != 0 {
		t.Errorf("IngestEntityStates returned %d states", len(states))
	}
	raw, err := h.Ingest(context.Background(), cfg)
	assertNamesBoth(t, "Ingest", err, rootA, rootB)
	if len(raw) != 0 {
		t.Errorf("Ingest returned %d entities", len(raw))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := h.Watch(ctx, cfg)
	assertNamesBoth(t, "Watch", err, rootA, rootB)
	if ch != nil {
		t.Error("Watch returned a channel")
	}
	if keys := store.keys(); len(keys) != 0 {
		t.Errorf("refused roots wrote blobs %v", keys)
	}
}

// Under the widest authority Validate accepts, a name too long to encode is
// published under its hashed form, not refused (#516).
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestImageLongNameUnderTheWidestAuthorityIsHashedNotRefused(t *testing.T) {
	authority := entityid.Authority{Org: strings.Repeat("o", entityid.MaxOrgLen), Platform: strings.Repeat("p", entityid.MaxAuthorityPairLen-entityid.MaxOrgLen)}
	if err := authority.Validate(); err != nil {
		t.Fatalf("widest authority refused: %v", err)
	}
	root := filepath.Join(t.TempDir(), strings.Repeat("s", 80))
	writeBytes(t, filepath.Join(root, strings.Repeat("deep/", 20)+"a-very-long-cover-name.png"), []byte("bytes"))

	store := newMemStore()
	h := imagehandler.New(imagehandler.WithStore(store))
	states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "image", path: root}, authority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}
	if len(states) != 1 {
		t.Fatalf("published %v, want one image", idsOf(states))
	}
	id := states[0].ID
	if len(id) > 256 || !strings.Contains(id, ".media.image.0h") {
		t.Errorf("id %q (len %d), want the hashed form within 256 bytes", id, len(id))
	}
	if got := h.RefusedCount(); got != 0 {
		t.Errorf("RefusedCount = %d, want 0", got)
	}
	if keys := store.keys(); len(keys) != 1 {
		t.Errorf("blobs %v, want the one original", keys)
	}
}

func assertNamesBoth(t *testing.T, op string, err error, a, b string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s accepted two roots with one system", op)
		return
	}
	if !strings.Contains(err.Error(), a) || !strings.Contains(err.Error(), b) {
		t.Errorf("%s refusal %q does not name both roots", op, err)
	}
}

func idsOf(states []*handler.EntityState) []string {
	out := make([]string, 0, len(states))
	for _, s := range states {
		out = append(out, s.ID)
	}
	return out
}
