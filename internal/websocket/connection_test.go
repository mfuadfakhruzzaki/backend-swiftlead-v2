package websocket

import (
	"encoding/json"
	"github.com/google/uuid"
	ws "github.com/gorilla/websocket"
	"github.com/swiftlead/backend-swiftlet/internal/auth"
	"github.com/swiftlead/backend-swiftlet/internal/config"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthenticatedConnection(t *testing.T) {
	cfg := &config.Config{JWTSecret: uuid.NewString(), CORSAllowedOrigins: []string{"https://ui.example.invalid"}}
	hub := NewHub()
	go hub.Run()
	handler := NewHandler(hub, cfg)
	server := httptest.NewServer(auth.Middleware(cfg.JWTSecret)(http.HandlerFunc(handler.ServeWS)))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws"
	token, err := auth.GenerateToken("one", "sim@example.invalid", "farmer", cfg.JWTSecret, 1)
	if err != nil {
		t.Fatal(err)
	}
	headers := http.Header{"Authorization": {"Bearer " + token}, "Origin": {"https://other.example.invalid"}}
	if c, resp, err := ws.DefaultDialer.Dial(url, headers); err == nil || resp == nil || resp.StatusCode != 403 {
		if c != nil {
			c.Close()
		}
		t.Fatal("foreign origin accepted")
	}
	headers.Set("Origin", cfg.CORSAllowedOrigins[0])
	c, _, err := ws.DefaultDialer.Dial(url, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	send := func(kind MessageType) {
		t.Helper()
		if err := c.WriteJSON(Message{Type: kind, Topic: "sensor"}); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(kind MessageType) {
		t.Helper()
		var got Message
		if err := c.ReadJSON(&got); err != nil || got.Type != kind {
			t.Fatalf("want %s got %s err %v", kind, got.Type, err)
		}
	}
	send(MessageTypeSubscribe)
	send(MessageTypePing)
	receive(MessageTypePong)
	if hub.GetTopicSubscriberCount("sensor") != 1 {
		t.Fatal("missing subscription")
	}
	hub.BroadcastOwner("two", Message{Type: "private"})
	hub.BroadcastOwner("one", Message{Type: "sensor_reading", Data: json.RawMessage(`{"value":0}`)})
	receive("sensor_reading")
	send(MessageTypeUnsubscribe)
	send(MessageTypePing)
	receive(MessageTypePong)
	if hub.GetTopicSubscriberCount("sensor") != 0 {
		t.Fatal("subscription retained")
	}
}
