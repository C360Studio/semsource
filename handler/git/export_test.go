package git

// SetRebuildHook makes every later poll rebuild of h fail with f's error
// after its fetch succeeded (nil restores normal rebuilds). Test-only.
func SetRebuildHook(h *Handler, f func() error) {
	if f == nil {
		h.rebuildHook.Store(nil)
		return
	}
	h.rebuildHook.Store(&f)
}

// SetHeadReadHook makes every later HEAD read run f between reading what HEAD
// names and resolving its commit (nil removes it). Test-only; the hook is
// package-wide, so a test that sets it must not run in parallel.
func SetHeadReadHook(f func()) {
	if f == nil {
		headReadHook.Store(nil)
		return
	}
	headReadHook.Store(&f)
}
