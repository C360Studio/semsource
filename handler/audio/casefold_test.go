package audio_test

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	audiohandler "github.com/c360studio/semsource/handler/audio"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// foldStore is a blob store that folds key case the way a case-insensitive
// filesystem does: keys differing only in case name one blob, and the later
// write wins.
type foldStore struct{ *memStore }

func (s foldStore) Put(ctx context.Context, key string, data []byte) error {
	return s.memStore.Put(ctx, strings.ToLower(key), data)
}

func (s foldStore) Get(ctx context.Context, key string) ([]byte, error) {
	return s.memStore.Get(ctx, strings.ToLower(key))
}

func (s foldStore) List(ctx context.Context, prefix string) ([]string, error) {
	return s.memStore.List(ctx, strings.ToLower(prefix))
}

func (s foldStore) Delete(ctx context.Context, key string) error {
	return s.memStore.Delete(ctx, strings.ToLower(key))
}

// Two roots whose systems differ only in case, sounds and Sounds, each hold
// a.mp3 with different bytes. On a case-folding store each entity's original
// must still read back its own bytes.
//
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestAudioBlobsRoundTripThroughACaseFoldingStore(t *testing.T) {
	base := t.TempDir()
	rootLower := filepath.Join(base, "a", "sounds")
	rootUpper := filepath.Join(base, "b", "Sounds")
	writeBytes(t, filepath.Join(rootLower, "a.mp3"), []byte("lower-case root's audio"))
	writeBytes(t, filepath.Join(rootUpper, "a.mp3"), []byte("upper-case root's audio"))

	store := foldStore{newMemStore()}
	h := audiohandler.New(audiohandler.WithStore(store))
	cfg := sourceConfig{typ: "audio", paths: []string{rootLower, rootUpper}}
	states, err := h.IngestEntityStates(context.Background(), cfg, testAuthority("acme"))
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	// EncodeInstance("a.mp3") = a_2emp3; the systems keep their case.
	want := map[string][]byte{
		"acme.test-platform.sounds.media.audio.a_2emp3": []byte("lower-case root's audio"),
		"acme.test-platform.Sounds.media.audio.a_2emp3": []byte("upper-case root's audio"),
	}
	seen := 0
	for _, s := range states {
		w, ok := want[s.ID]
		if !ok {
			t.Errorf("unexpected entity %s", s.ID)
			continue
		}
		seen++
		ref, _ := objectOf(s, source.MediaStorageRef).(string)
		data, err := store.Get(context.Background(), ref)
		if err != nil {
			t.Fatalf("%s: read %q: %v", s.ID, ref, err)
		}
		if !bytes.Equal(data, w) {
			t.Errorf("%s: original at %q reads back %q, want %q", s.ID, ref, data, w)
		}
	}
	if seen != len(want) {
		t.Errorf("got %d of the %d expected entities", seen, len(want))
	}
}
