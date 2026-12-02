//go:build qualification

package setup03a

import "testing"

// TestPortAllocator_NeverRepeatsAndReportsExhaustion: every port in the range
// is handed out once, a busy port is skipped, and the request after the last
// candidate fails instead of wrapping to a port already given out (#530).
// spec: integration-fixture-reproducibility / Fixture startup and cleanup have bounded ownership
func TestPortAllocator_NeverRepeatsAndReportsExhaustion(t *testing.T) {
	busy := 101
	a := newPortAllocator(100, 104, 2, func(port int) bool { return port != busy })

	seen := map[int]bool{}
	for range 3 {
		port, err := a.take()
		if err != nil {
			t.Fatalf("take: %v", err)
		}
		if port == busy {
			t.Fatalf("take returned busy port %d", port)
		}
		if seen[port] {
			t.Fatalf("take returned %d twice", port)
		}
		seen[port] = true
	}
	if port, err := a.take(); err == nil {
		t.Fatalf("take after the last candidate returned %d, want an exhaustion error", port)
	}
}
