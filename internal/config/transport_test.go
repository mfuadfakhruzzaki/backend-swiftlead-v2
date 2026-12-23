package config

import (
	"github.com/google/uuid"
	"math"
	"testing"
)

func TestSecureTransport(t *testing.T) {
	cfg := Config{Env: "production", PostgresDSN: "local", JWTSecret: uuid.NewString(), JWTExpirationHours: 1, MQTTBroker: "ssl://broker.invalid:8883", MQTTUseTLS: true, MQTTClientCert: "client.crt", MQTTClientKey: "client.key", MQTTKeepAlive: 30, MQTTConnectTimeout: 5}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Config){"missing key": func(c *Config) { c.MQTTClientKey = "" }, "missing cert": func(c *Config) { c.MQTTClientCert = "" }, "wrong scheme": func(c *Config) { c.MQTTBroker = "tcp://broker:1883" }, "tls disabled": func(c *Config) { c.MQTTUseTLS = false }, "no verify": func(c *Config) { c.MQTTSkipVerify = true }, "nan": func(c *Config) { c.PumpAutoOffSeconds = math.NaN() }, "invalid ai": func(c *Config) { c.AIEngineEnabled = true; c.AIEngineURL = "file:///dev/null" }} {
		v := cfg
		mutate(&v)
		if v.Validate() == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
