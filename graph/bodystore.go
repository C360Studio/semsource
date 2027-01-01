package graph

import (
	"bytes"
	"context"
	"time"

	"github.com/c360studio/semengine/storage"
)

// Verbatim-body storage addressing (ADR-062 hydration contract). The producers
// (ast-source, doc-source) offload each entity's verbatim body to BodyStoreBucket
// and stamp BodyStoreInstance into the entity's body-handle triples; the fusion
// gateway (code-context) maps BodyStoreInstance back to the same store and
// dereferences the handle. Producer and resolver MUST agree on both — a mismatch
// yields a (nil, nil) body with NO error (the resolver just can't find the
// instance) — so they live here once rather than as copies across packages.
const (
	// BodyStoreInstance is the storage COMPONENT instance name stamped into
	// StorageReference.StorageInstance (gh#400) and mapped by the resolver. It
	// must also match run.go's "objectstore" storage component name.
	BodyStoreInstance = "objectstore"

	// BodyStoreBucket is the JetStream ObjectStore bucket verbatim bodies live in.
	BodyStoreBucket = "CONTENT"
)

// bodyCheckTimeout bounds the read StoreBody makes before a write. A healthy
// store answers in milliseconds; a body whose chunks are gone never answers.
const bodyCheckTimeout = 2 * time.Second

// StoreBody stores a content-addressed body at key unless the store already
// holds the same bytes. Putting them again deletes the chunks a concurrent read
// is waiting for, and the word index then sets the whole store aside for up to
// 30 s (#969).
//
// It reads the bytes, not just the object's digest: the digest sits in a
// separate record that outlives lost chunks, so it would pass a damaged body.
// Any read that does not return the same bytes in time, whatever the reason,
// leads to the write, whose error is the one returned.
func StoreBody(ctx context.Context, store storage.Store, key string, body []byte) error {
	readCtx, cancel := context.WithTimeout(ctx, bodyCheckTimeout)
	stored, err := store.Get(readCtx, key)
	cancel()
	if err == nil && bytes.Equal(stored, body) {
		return nil
	}
	return store.Put(ctx, key, body)
}
