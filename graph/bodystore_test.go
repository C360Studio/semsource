package graph

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/c360studio/semengine/storage"
)

// scriptedStore answers Get as its test says and records each Put.
type scriptedStore struct {
	storage.Store
	get    func(ctx context.Context) ([]byte, error)
	putErr error
	puts   []string
}

func (s *scriptedStore) Get(ctx context.Context, _ string) ([]byte, error) { return s.get(ctx) }

func (s *scriptedStore) Put(ctx context.Context, key string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.puts = append(s.puts, key+"="+string(data))
	return s.putErr
}

// spec: doc-passage-chunking / A document body is never silently unindexed
func TestStoreBody(t *testing.T) {
	errRead, errWrite := errors.New("read failed"), errors.New("store is read-only")
	returns := func(data string, err error) func(context.Context) ([]byte, error) {
		return func(context.Context) ([]byte, error) { return []byte(data), err }
	}
	hangs := func(ctx context.Context) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	for _, tc := range []struct {
		name     string
		get      func(context.Context) ([]byte, error)
		putErr   error
		wantPut  bool
		wantErr  error
		wantTook time.Duration
	}{
		{name: "same bytes stored", get: returns("body", nil), putErr: errWrite},
		{name: "missing", get: returns("", storage.ErrObjectNotFound), wantPut: true},
		{name: "damaged", get: returns("bod", nil), wantPut: true},
		{name: "same bytes, but the read reports damage", get: returns("body", errRead), wantPut: true},
		{name: "read never answers", get: hangs, wantPut: true, wantTook: 2 * time.Second},
		{name: "missing and not writable", get: returns("", storage.ErrObjectNotFound), putErr: errWrite,
			wantPut: true, wantErr: errWrite},
		{name: "unreadable and not writable", get: returns("", errRead), putErr: errWrite,
			wantPut: true, wantErr: errWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &scriptedStore{get: tc.get, putErr: tc.putErr}
				start := time.Now()
				err := StoreBody(t.Context(), store, "doc:k", []byte("body"))
				if !errors.Is(err, tc.wantErr) {
					t.Errorf("error = %v, want %v", err, tc.wantErr)
				}
				if took := time.Since(start); took != tc.wantTook {
					t.Errorf("took %s, want %s", took, tc.wantTook)
				}
				if got := len(store.puts) == 1 && store.puts[0] == "doc:k=body"; got != tc.wantPut || len(store.puts) > 1 {
					t.Errorf("puts = %q, want a write of the body: %v", store.puts, tc.wantPut)
				}
			})
		})
	}
}
