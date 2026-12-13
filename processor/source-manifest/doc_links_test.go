package sourcemanifest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestDocLinksFold walks the fold (doc-links-status D3) with literal inputs
// and expected states. The wrong behaviour it guards: another source's
// accepted, covered request clearing a source that gave up with a passage
// never visible, and a request accepted after the service's stop counting as
// reconciled.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestDocLinksFold(t *testing.T) {
	src := func(name, links string) SourceStatus { return SourceStatus{InstanceName: name, DocLinks: links} }
	cases := []struct {
		name      string
		sources   []SourceStatus
		svc       string
		svcErr    error
		available bool
		state     string
		reason    bool
	}{
		{"service unavailable comes first", []SourceStatus{src("docs", "gave_up")}, "", errors.New("no responders"), false, "", true},
		{"a source's give-up holds while another source's pass succeeded",
			[]SourceStatus{src("docs", "gave_up"), src("code", "requested")}, `{"state":"reconciled"}`, nil, true, "gave_up", true},
		{"a source's give-up holds over the service's pending",
			[]SourceStatus{src("docs", "gave_up"), src("code", "requested")}, `{"state":"pending","reason":"owed"}`, nil, true, "gave_up", true},
		{"the service's stop", []SourceStatus{src("docs", "requested")}, `{"state":"gave_up","reason":"stopped"}`, nil, true, "gave_up", true},
		{"the service's stop outranks a source still awaiting",
			[]SourceStatus{src("docs", "awaiting")}, `{"state":"gave_up","reason":"stopped"}`, nil, true, "gave_up", true},
		{"a request accepted after the stop reopens work, not reconciled",
			[]SourceStatus{src("docs", "requested")}, `{"state":"pending","reason":"owed"}`, nil, true, "pending", true},
		{"a source not yet accepted is pending even when the service has nothing",
			[]SourceStatus{src("docs", "awaiting"), {InstanceName: "watched"}}, `{"state":"none_requested"}`, nil, true, "pending", true},
		{"a source not yet accepted is pending over an earlier success",
			[]SourceStatus{src("docs", "awaiting"), src("code", "requested")}, `{"state":"reconciled"}`, nil, true, "pending", true},
		{"retrying", []SourceStatus{src("docs", "requested")}, `{"state":"retrying","reason":"links pass failed, waiting for retry"}`, nil, true, "retrying", true},
		{"reconciled", []SourceStatus{src("docs", "requested"), {InstanceName: "watched"}}, `{"state":"reconciled"}`, nil, true, "reconciled", false},
		{"only watched sources", []SourceStatus{{InstanceName: "watched"}}, `{"state":"none_requested"}`, nil, true, "none_requested", false},
		{"a reply without a state is unavailable", nil, `{}`, nil, false, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := json.Marshal(StatusPayload{Sources: tc.sources})
			var got docLinksStatus
			if err := json.Unmarshal(DocLinksJSON(status, []byte(tc.svc), tc.svcErr), &got); err != nil {
				t.Fatal(err)
			}
			if got.Available != tc.available || got.State != tc.state || (got.Reason != "") != tc.reason {
				t.Fatalf("got %+v, want available %v state %q reason present %v", got, tc.available, tc.state, tc.reason)
			}
		})
	}
}

// TestHTTPStatusCarriesDocLinks: /source-manifest/status carries doc_links
// from the aggregated sources and the service's reply, and an unanswered
// service gives available:false with the rest of the payload intact.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestHTTPStatusCarriesDocLinks(t *testing.T) {
	c := newCapabilityTestComponent(t, PhaseReady, true, map[string]capabilityStatusResult{})
	c.statusData = mustMarshal(t, &StatusPayload{Namespace: "acme", Phase: PhaseReady,
		Sources:   []SourceStatus{{InstanceName: "docs", SourceType: "docs", Phase: SourcePhaseWatching, DocLinks: "awaiting"}},
		Timestamp: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)})
	read := func() map[string]json.RawMessage {
		rec := httptest.NewRecorder()
		c.handleStatus(rec, httptest.NewRequest(http.MethodGet, "/source-manifest/status", nil))
		var body map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v: %s", err, rec.Body.String())
		}
		return body
	}

	c.linksRequest = func(context.Context) ([]byte, error) { return []byte(`{"state":"none_requested"}`), nil }
	body := read()
	var links docLinksStatus
	if err := json.Unmarshal(body["doc_links"], &links); err != nil {
		t.Fatal(err)
	}
	if !links.Available || links.State != "pending" || links.Reason == "" {
		t.Fatalf("doc_links = %s, want available pending with a reason", body["doc_links"])
	}

	c.linksRequest = func(context.Context) ([]byte, error) { return nil, errors.New("no responders") }
	body = read()
	links = docLinksStatus{}
	if err := json.Unmarshal(body["doc_links"], &links); err != nil {
		t.Fatal(err)
	}
	if links.Available || links.Reason == "" {
		t.Fatalf("doc_links = %s, want available:false with a reason", body["doc_links"])
	}
	if string(body["phase"]) != `"ready"` {
		t.Fatalf("phase = %s, want the rest of the payload intact", body["phase"])
	}
}
