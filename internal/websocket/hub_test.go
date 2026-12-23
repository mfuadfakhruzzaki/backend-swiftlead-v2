package websocket

import (
	"encoding/json"
	"testing"
	"time"
)

func TestOwnerEvent(t *testing.T) {
	h := NewHub()
	go h.Run()
	owner := NewClient(h, nil, "owner")
	other := NewClient(h, nil, "other")
	h.register <- owner
	h.register <- other
	h.BroadcastOwner("owner", Message{Type: "sensor_reading", Data: json.RawMessage(`{"value":28.5}`)})
	h.BroadcastOwner("other", Message{Type: "barrier"})
	for client, expected := range map[*Client]MessageType{owner: "sensor_reading", other: "barrier"} {
		select {
		case b := <-client.Send:
			var m Message
			if json.Unmarshal(b, &m) != nil || m.Type != expected {
				t.Fatal(string(b))
			}
		case <-time.After(time.Second):
			t.Fatal("event missing")
		}
		h.unregister <- client
	}
}
