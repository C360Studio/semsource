package sourcemanifest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/c360studio/semsource/graph"
)

// docLinksStatus is the status surface's doc_links object (doc-links-status):
// whether the doc-to-code links owed for sources indexed once have landed.
type docLinksStatus struct {
	Available bool   `json:"available"`
	State     string `json:"state,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// DocLinksJSON is the doc_links object both status surfaces carry (HTTP
// /source-manifest/status and MCP source_status), from the aggregated status
// payload they serve and the staleness service's raw reply on
// graph.LinksStatusSubject (doc-links-status D1, D3).
func DocLinksJSON(statusRaw, linksRaw []byte, linksErr error) json.RawMessage {
	var snapshot StatusPayload
	if err := json.Unmarshal(statusRaw, &snapshot); err != nil {
		snapshot.Sources = nil // no source report to fold; the service still answers
	}
	svc, err := decodeLinksStatus(linksRaw, linksErr)
	data, mErr := json.Marshal(foldDocLinks(snapshot.Sources, svc, err))
	if mErr != nil {
		return json.RawMessage(`{"available":false,"reason":"doc_links marshal failed"}`)
	}
	return data
}

// requestLinksStatus asks the staleness service on graph.LinksStatusSubject,
// bounded by the readiness timeout.
func (c *Component) requestLinksStatus(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, c.workbenchReadinessTimeout())
	defer cancel()
	switch {
	case c.linksRequest != nil:
		return c.linksRequest(ctx)
	case c.client != nil:
		return c.client.RequestClassified(ctx, graph.LinksStatusSubject, nil, c.workbenchReadinessTimeout())
	default:
		return nil, errors.New("no NATS client")
	}
}

// decodeLinksStatus decodes the staleness service's reply.
func decodeLinksStatus(raw []byte, err error) (graph.LinksStatus, error) {
	if err != nil {
		return graph.LinksStatus{}, err
	}
	var st graph.LinksStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return graph.LinksStatus{}, fmt.Errorf("decode links status: %w", err)
	}
	if st.State == "" {
		return graph.LinksStatus{}, errors.New("links status reply carries no state")
	}
	return st, nil
}

// foldDocLinks computes doc_links, first match wins (doc-links-status D3):
// the service not answering; a source that gave up, which holds whatever
// another source's pass achieved, since that pass cannot cover a passage that
// was never visible; the service's own give-up, until its next accepted
// request; a source whose request is not yet accepted; then the service's
// state.
func foldDocLinks(sources []SourceStatus, svc graph.LinksStatus, svcErr error) docLinksStatus {
	if svcErr != nil {
		return docLinksStatus{Reason: "staleness service did not answer: " + svcErr.Error()}
	}
	for _, s := range sources {
		if s.DocLinks == graph.LinksGaveUp {
			return docLinksStatus{Available: true, State: graph.LinksGaveUp,
				Reason: "source " + s.InstanceName + " gave up on its links request; its doc links stay unwritten"}
		}
	}
	if svc.State == graph.LinksGaveUp {
		return docLinksStatus{Available: true, State: svc.State, Reason: svc.Reason}
	}
	for _, s := range sources {
		if s.DocLinks == graph.LinksAwaiting {
			return docLinksStatus{Available: true, State: graph.LinksPending,
				Reason: "source " + s.InstanceName + " has not yet had its links request accepted"}
		}
	}
	return docLinksStatus{Available: true, State: svc.State, Reason: svc.Reason}
}
