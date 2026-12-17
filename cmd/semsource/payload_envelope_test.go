package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
)

// TestPublishedEnvelopesDecodeThroughTheBootstrapRegistry: entities are the one
// payload SemSource publishes as a typed envelope. graph-ingest decodes them
// with the payload registry the service is built with, so their type must be
// registered there (#270).
//
// spec: openspec/specs/advertised-surface-coverage/spec.md#Requirement: Published envelopes decode through the bootstrap registry
func TestPublishedEnvelopesDecodeThroughTheBootstrapRegistry(t *testing.T) {
	reg, err := buildPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	decoder := message.NewDecoder(reg)

	published := []struct {
		msgType message.Type
		payload message.Payload
	}{
		{graph.EntityType, &graph.EntityPayload{ID: "acme.test-a1b2c3.repo.git.commit.one", IndexingProfileHint: graph.IndexingProfileControl}},
	}
	for _, p := range published {
		t.Run(p.msgType.String(), func(t *testing.T) {
			data, err := json.Marshal(message.NewBaseMessage(p.msgType, p.payload, "semsource"))
			if err != nil {
				t.Fatal(err)
			}
			msg, err := decoder.Decode(data)
			if err != nil {
				t.Fatalf("decode %s envelope: %v", p.msgType, err)
			}
			if got, want := reflect.TypeOf(msg.Payload()), reflect.TypeOf(p.payload); got != want {
				t.Fatalf("decoded payload type = %v, want %v", got, want)
			}
		})
	}
}
