package supersession

import (
	"context"
	"encoding/json"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/projection"
)

const sourceProjectionSubject = "graph.lifecycle.source"

// lifecycleMutator is the part of *projection.MutationClient a lifecycle pass
// uses. ReadAuthoritative is the exact-ID read (graph-ingest's entity verb, a
// direct ENTITY_STATES get), which readOmittedStale uses.
type lifecycleMutator interface {
	Reconcile(context.Context, projection.ReconcileMutation) (projection.MutationReceipt, error)
	ReadAuthoritative(context.Context, string) (*gtypes.ExactEntity, error)
}

// handleSourceProjection retains a stateless refusal for clients of the retired API.
func (c *Component) handleSourceProjection(_ context.Context, _ []byte) ([]byte, error) {
	return json.Marshal(struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{
		Error: struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}{
			Code: "SOURCE_LIFECYCLE_UNAVAILABLE", Message: "source lifecycle projection is unavailable",
		},
	})
}
