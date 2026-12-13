package graph

// LinksStatusSubject is the NATS request/reply subject on which
// processor/supersession reports the links-only work it owes (doc-links-status
// D1). The request body is ignored; the reply is a LinksStatus.
const LinksStatusSubject = "graph.lifecycle.links.status"

// Doc-link states on the status surface (doc-links-status D3). The staleness
// service reports pending, retrying, or its one idle outcome (none_requested,
// gave_up, reconciled); source-manifest folds that with the sources' reports.
const (
	LinksPending       = "pending"
	LinksRetrying      = "retrying"
	LinksGaveUp        = "gave_up"
	LinksReconciled    = "reconciled"
	LinksNoneRequested = "none_requested"
)

// Doc-link values a source indexed once reports for its own links request
// (doc-links-status D2), beside LinksGaveUp: awaiting until the staleness
// service accepted the request, then requested.
const (
	LinksAwaiting  = "awaiting"
	LinksRequested = "requested"
)

// LinksStatus is the staleness service's reply on LinksStatusSubject.
type LinksStatus struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}
