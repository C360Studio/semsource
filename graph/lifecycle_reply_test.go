package graph

import "testing"

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestLifecycleTriggerReplyMeansAccepted(t *testing.T) {
	resp, err := decodeLifecycleTriggerReply([]byte(`{"accepted":true,"entities":0,"paths":0,"marked":0,"cleared":0}`))
	if err != nil || !resp.Accepted {
		t.Fatalf("accepted reply: resp=%+v err=%v", resp, err)
	}
	// A reply that does not say accepted is not a queued pass, whatever else
	// it carries.
	for _, reply := range []string{`{"entities":3,"marked":1}`, `{"accepted":false}`, `not json`} {
		if _, err := decodeLifecycleTriggerReply([]byte(reply)); err == nil {
			t.Errorf("reply %s treated as success", reply)
		}
	}
}
