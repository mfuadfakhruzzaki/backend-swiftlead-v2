package mqtt

import (
	"context"
	"encoding/json"
	"errors"
	paho "github.com/eclipse/paho.mqtt.golang"
	"github.com/swiftlead/backend-swiftlet/internal/config"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"testing"
	"time"
)

type packet struct {
	paho.Message
	retained bool
	body     string
}

func (p packet) Topic() string   { return "swiftlead/tel/02:00:00:00:00:01" }
func (p packet) Retained() bool  { return p.retained }
func (p packet) Payload() []byte { return []byte(p.body) }
func TestMessageHandler(t *testing.T) {
	c := NewClient(&config.Config{MQTTTopicPrefix: "swiftlead/tel"})
	calls := 0
	c.SetHandler(func(ctx context.Context, p *models.SensorPayload) error {
		calls++
		if _, ok := ctx.Deadline(); !ok || p.Temp != 0 || p.Humidity != 100 {
			t.Error("lost deadline or real zero")
		}
		return errors.New("storage unavailable")
	})
	msg := packet{body: `{"esp32_uid":"020000000001","temp":0,"rh":100,"nh3":0}`}
	c.messageHandler(nil, msg)
	msg.retained = true
	c.messageHandler(nil, msg)
	msg.retained = false
	msg.body = `{}`
	c.messageHandler(nil, msg)
	if calls != 1 {
		t.Fatal(calls)
	}
}

type receipt struct {
	paho.Token
	ok  bool
	err error
}

func (r receipt) WaitTimeout(time.Duration) bool { return r.ok }
func (r receipt) Error() error                   { return r.err }

type broker struct {
	paho.Client
	ack  receipt
	sent int
}

func (b *broker) IsConnectionOpen() bool { return true }
func (b *broker) Publish(topic string, qos byte, retain bool, data interface{}) paho.Token {
	var req models.PumpControlRequest
	if topic != "swiftlead/cmd/pump/set" || qos != 1 || retain || json.Unmarshal(data.([]byte), &req) != nil || req.Action != "sprayer_set" || req.Value != 1 {
		panic("wrong pump wire format")
	}
	b.sent++
	return b.ack
}
func (b *broker) Subscribe(string, byte, paho.MessageHandler) paho.Token { return b.ack }
func TestBrokerAcknowledgments(t *testing.T) {
	b := &broker{}
	c := NewClient(&config.Config{MQTTTopicPrefix: "swiftlead/tel"})
	c.client = b
	if c.Subscribe() == nil || c.PublishPumpCommand(1) == nil || b.sent != 0 {
		t.Fatal("not subscribed")
	}
	b.ack.ok = true
	if err := c.Subscribe(); err != nil {
		t.Fatal(err)
	}
	if err := c.PublishPumpCommand(1); err != nil {
		t.Fatal(err)
	}
	b.ack.err = errors.New("publish failed")
	if err := c.PublishPumpCommand(1); !errors.Is(err, b.ack.err) {
		t.Fatal(err)
	}
	b.ack.ok = false
	if c.PublishPumpCommand(1) == nil {
		t.Fatal("missing timeout")
	}
	c.onConnectionLost(b, b.ack.err)
	if c.IsConnected() || c.PublishPumpCommand(1) == nil || b.sent != 3 {
		t.Fatal("disconnected publish")
	}
}
