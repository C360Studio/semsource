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
