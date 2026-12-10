package astsource

import (
	"io"
	"log/slog"
	"testing"

	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/linkvis/linkvistest"
)

// TestAFrozenSeedPastItsLinkBoundShowsDegradedHealth: a frozen source whose
// seed never became visible within the bound reports degraded through its
// public health, still healthy (it answers) and naming the cause.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestAFrozenSeedPastItsLinkBoundShowsDegradedHealth(t *testing.T) {
	c := &Component{running: true, publisher: &entitypub.Publisher{}}
	if h := c.Health(); h.Status != "running" {
		t.Fatalf("before: %+v", h)
	}
	linkvistest.RunPastBound(t, &c.lifecycleFailing, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if h := c.Health(); !h.Healthy || h.Status != "degraded" || h.LastError == "" {
		t.Fatalf("past the bound: %+v; want healthy, degraded, with a cause", h)
	}
}
