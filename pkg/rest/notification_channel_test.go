package rest

import (
	"encoding/json"
	"testing"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// TestNotificationChannelOutputJSONType checks that a channel event has type
// "notification", so a stream line is a union discriminated on type with
// server_error.
func TestNotificationChannelOutputJSONType(t *testing.T) {
	event := notificationChannelOutputJSON(&convdb.NotificationChannelOutput{
		NotificationChannelOffset: 1,
		OutputID:                  1,
		ItemType:                  conversation.RequestOutputTypeMessage,
		Data:                      serializable.VString("hi"),
		ConversationID:            1,
		RequestID:                 1,
	})
	b, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var line struct {
		Type   string `json:"type"`
		Output struct {
			Type string `json:"type"`
		} `json:"output"`
	}
	if err := json.Unmarshal(b, &line); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if line.Type != "notification" {
		t.Errorf("type = %q, want notification", line.Type)
	}
	if line.Output.Type != string(conversation.RequestOutputTypeMessage) {
		t.Errorf("output type = %q, want message", line.Output.Type)
	}
}
