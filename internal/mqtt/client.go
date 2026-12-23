package mqtt

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pahomqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/swiftlead/backend-swiftlet/internal/config"
	"github.com/swiftlead/backend-swiftlet/internal/metrics"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/pkg/logger"
)

// MessageHandler is a function that processes incoming MQTT messages
type MessageHandler func(ctx context.Context, payload *models.SensorPayload) error

// Client wraps the Paho MQTT client
type Client struct {
	subscribed  atomic.Bool
	client      pahomqtt.Client
	cfg         *config.Config
	handler     MessageHandler
	mu          sync.RWMutex
	stateSyncFn func() // invoked in a goroutine on every (re)connect to re-sync actuator states
}

// NewClient creates a new MQTT client
func NewClient(cfg *config.Config) *Client {
	return &Client{
		cfg: cfg,
	}
}

// SetHandler sets the message handler for incoming sensor data
func (c *Client) SetHandler(handler MessageHandler) {
	c.handler = handler
}

// SetStateSyncCallback registers a function that is called (in a goroutine) after
// every successful (re)connect so that actuator desired-states can be re-published
// to hardware that may have restarted while the broker was unreachable.
func (c *Client) SetStateSyncCallback(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stateSyncFn = fn
}

// Connect establishes connection to the MQTT broker
func (c *Client) Connect() error {
	opts := pahomqtt.NewClientOptions()
	opts.AddBroker(c.cfg.MQTTBroker)
	opts.SetClientID(c.cfg.MQTTClientID)
	opts.SetKeepAlive(time.Duration(c.cfg.MQTTKeepAlive) * time.Second)
	opts.SetConnectTimeout(time.Duration(c.cfg.MQTTConnectTimeout) * time.Second)
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(30 * time.Second)

	if c.cfg.MQTTUsername != "" {
		opts.SetUsername(c.cfg.MQTTUsername)
		opts.SetPassword(c.cfg.MQTTPassword)
	}

	// Configure TLS if enabled
	if c.cfg.MQTTUseTLS {
		tlsConfig, err := c.newTLSConfig()
		if err != nil {
			return fmt.Errorf("failed to configure MQTT TLS: %w", err)
		}
		opts.SetTLSConfig(tlsConfig)
		logger.Info("MQTT TLS enabled")
	}

	opts.SetOnConnectHandler(c.onConnect)
	opts.SetConnectionLostHandler(c.onConnectionLost)
	opts.SetReconnectingHandler(c.onReconnecting)

	c.client = pahomqtt.NewClient(opts)

	token := c.client.Connect()
	if token.Wait() && token.Error() != nil {
		return fmt.Errorf("failed to connect to MQTT broker: %w", token.Error())
	}

	logger.Info("Connected to MQTT broker")
	return nil
}

// Subscribe subscribes to sensor telemetry topics
func (c *Client) Subscribe() error {
	topic := c.cfg.MQTTTopicPrefix + "/+"
	token := c.client.Subscribe(topic, 1, c.messageHandler)
	if !token.WaitTimeout(10 * time.Second) {
		return fmt.Errorf("subscription timeout")
	}
	if token.Error() != nil {
		return fmt.Errorf("failed to subscribe to topic %s: %w", topic, token.Error())
	}
	if ack, ok := token.(*pahomqtt.SubscribeToken); ok && ack.Result()[topic] == 0x80 {
		return fmt.Errorf("MQTT subscription rejected")
	}
	c.subscribed.Store(true)
	logger.Info("Subscribed to MQTT topic: %s", topic)
	return nil
}

// Publish publishes a message to a topic
func (c *Client) Publish(topic string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	if !c.IsConnected() {
		return fmt.Errorf("MQTT unavailable")
	}
	token := c.client.Publish(topic, 1, false, data)
	if !token.WaitTimeout(5 * time.Second) {
		return fmt.Errorf("MQTT publish timeout")
	}
	if token.Error() != nil {
		return token.Error()
	}
	return nil
}

// PublishAudioCommand publishes an audio control command
func (c *Client) PublishAudioCommand(action string, value int) error {
	payload := map[string]interface{}{
		"action": action,
		"value":  value,
	}
	return c.Publish("swiftlead/cmd/lmb/set", payload)
}

// PublishPumpCommand publishes a pump control command.
// The gateway subscribes to swiftlead/cmd/# and routes the command via ESP-NOW
// to the pump node. Per-gateway isolation requires a firmware update; for now
// the broadcast topic is sufficient for single-RBW deployments.
func (c *Client) PublishPumpCommand(value int) error {
	if value != 0 && value != 1 {
		return fmt.Errorf("invalid pump value")
	}
	payload := map[string]interface{}{
		"action": "sprayer_set",
		"value":  value,
	}
	return c.Publish("swiftlead/cmd/pump/set", payload)
}

// newTLSConfig creates a TLS configuration for the MQTT connection.
// Supports CA certificate, mutual TLS (client cert + key) and verified servers.
func (c *Client) newTLSConfig() (*tls.Config, error) {
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
	}

	// Load CA certificate if provided
	if c.cfg.MQTTCACert != "" {
		caCert, err := os.ReadFile(c.cfg.MQTTCACert)
		if err != nil {
			return nil, fmt.Errorf("failed to read CA cert %s: %w", c.cfg.MQTTCACert, err)
		}
		caCertPool := x509.NewCertPool()
		if !caCertPool.AppendCertsFromPEM(caCert) {
			return nil, fmt.Errorf("failed to parse CA cert %s", c.cfg.MQTTCACert)
		}
		tlsConfig.RootCAs = caCertPool
	}

	// Load client certificate and key for mutual TLS
	if c.cfg.MQTTClientCert != "" && c.cfg.MQTTClientKey != "" {
		cert, err := tls.LoadX509KeyPair(c.cfg.MQTTClientCert, c.cfg.MQTTClientKey)
		if err != nil {
			return nil, fmt.Errorf("failed to load client cert/key: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	return tlsConfig, nil
}

// Disconnect closes the MQTT connection
func (c *Client) Disconnect() {
	if c.client != nil && c.client.IsConnected() {
		c.client.Disconnect(1000)
		metrics.MQTTConnectionStatus.Set(0)
		logger.Info("Disconnected from MQTT broker")
	}
}

// IsConnected checks if client is connected
func (c *Client) IsConnected() bool {
	return c.client != nil && c.client.IsConnectionOpen() && c.subscribed.Load()
}

// Callbacks
func (c *Client) onConnect(client pahomqtt.Client) {
	logger.Info("MQTT connected, subscribing to topics...")
	c.subscribed.Store(false)
	if err := c.Subscribe(); err != nil {
		logger.Error("Failed to subscribe: %v", err)
		return
	}
	metrics.MQTTConnectionStatus.Set(1)

	// Restore a safe state on the isolated broker after reconnect.
	c.mu.RLock()
	fn := c.stateSyncFn
	c.mu.RUnlock()
	if fn != nil {
		go fn()
	}
}

func (c *Client) onConnectionLost(client pahomqtt.Client, err error) {
	c.subscribed.Store(false)
	logger.Warn("MQTT connection lost: %v", err)
	metrics.MQTTConnectionStatus.Set(0)
}

func (c *Client) onReconnecting(client pahomqtt.Client, opts *pahomqtt.ClientOptions) {
	logger.Info("MQTT reconnecting...")
}

// messageHandler processes incoming MQTT messages
func (c *Client) messageHandler(client pahomqtt.Client, msg pahomqtt.Message) {
	logger.Debug("Received MQTT message on topic: %s", msg.Topic())
	metrics.MQTTMessagesReceived.Inc()

	if msg.Retained() {
		return
	} // never actuate from a broker replay
	payload, err := parseTelemetry(c.cfg.MQTTTopicPrefix, msg.Topic(), msg.Payload(), time.Now())
	if err != nil {
		logger.Error("Failed to parse MQTT message: %v", err)
		metrics.MQTTMessageErrors.Inc()
		return
	}

	if c.handler != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := c.handler(ctx, &payload); err != nil {
			logger.Error("Failed to process sensor payload: %v", err)
			metrics.MQTTMessageErrors.Inc()
		}
	}
}

var macPattern = regexp.MustCompile(`(?i)^([a-f0-9]{12}|([a-f0-9]{2}:){5}[a-f0-9]{2})$`)

func parseTelemetry(prefix, topic string, body []byte, now time.Time) (models.SensorPayload, error) {
	var p models.SensorPayload
	if len(body) > 4096 {
		return p, fmt.Errorf("telemetry too large")
	}
	// Pointers distinguish a legitimate zero from a missing or null measurement.
	var wire struct {
		*models.SensorPayload
		Temp *float64 `json:"temp"`
		RH   *float64 `json:"rh"`
		NH3  *float64 `json:"nh3"`
	}
	wire.SensorPayload = &p
	if err := json.Unmarshal(body, &wire); err != nil {
		return p, err
	}
	uid, ok := strings.CutPrefix(topic, prefix+"/")
	normalize := func(v string) string { return strings.ToUpper(strings.ReplaceAll(v, ":", "")) }
	if !ok || !macPattern.MatchString(uid) || !macPattern.MatchString(p.ESP32UID) || normalize(uid) != normalize(p.ESP32UID) {
		return p, fmt.Errorf("invalid telemetry identity")
	}
	if wire.Temp == nil || wire.RH == nil || wire.NH3 == nil || *wire.Temp < -40 || *wire.Temp > 125 || *wire.RH < 0 || *wire.RH > 100 || *wire.NH3 < 0 || p.Timestamp < 0 || p.Timestamp > now.Unix()+300 || p.Seq < 0 || p.Seq > 65535 {
		return p, fmt.Errorf("invalid telemetry fields")
	}
	p.Temp, p.Humidity, p.Ammonia = *wire.Temp, *wire.RH, *wire.NH3
	return p, nil
}
