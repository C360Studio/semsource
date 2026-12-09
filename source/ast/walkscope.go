package ast

import (
	"context"
	"sync"
)

// WalkScope holds values a parser derives once per bulk directory walk and
// shares only with the file parses that walk starts (go-test-implementers D5).
// It expires with its owning walk: a watch or standalone parse carries no
// scope and derives its own per-file values, even while a walk is in progress.
type WalkScope struct {
	mu   sync.Mutex
	vals map[any]any
}

type walkScopeKey struct{}

// WithWalkScope returns ctx carrying a fresh WalkScope. A bulk walk calls it
// once and passes the result to every ParseFile it starts.
func WithWalkScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, walkScopeKey{}, &WalkScope{vals: make(map[any]any)})
}

// WalkScopeFrom returns ctx's WalkScope, or nil outside a bulk walk.
func WalkScopeFrom(ctx context.Context) *WalkScope {
	s, _ := ctx.Value(walkScopeKey{}).(*WalkScope)
	return s
}

// Value returns the scope's value under key, calling build on first use.
// build runs under the scope's lock; a build error is returned and nothing is
// stored, so a canceled build never leaves a partial value behind.
func (s *WalkScope) Value(key any, build func() (any, error)) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.vals[key]; ok {
		return v, nil
	}
	v, err := build()
	if err != nil {
		return nil, err
	}
	s.vals[key] = v
	return v, nil
}

// Peek returns the scope's value under key without building one.
func (s *WalkScope) Peek(key any) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vals[key]
	return v, ok
}
