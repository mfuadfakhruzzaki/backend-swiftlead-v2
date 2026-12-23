package config

import (
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	good := Config{PostgresDSN: "local", JWTSecret: strings.Repeat("x", 32), JWTExpirationHours: 1, MQTTBroker: "tcp://localhost:1883", MQTTKeepAlive: 30, MQTTConnectTimeout: 5}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []func(*Config){func(c *Config) { c.JWTSecret = "short" }, func(c *Config) { c.MinIOEndpoint = "partial" }, func(c *Config) { c.MQTTBroker = "" }, func(c *Config) { c.Env = "production" }, func(c *Config) { c.PumpAutoOffSeconds = -1 }} {
		c := good
		bad(&c)
		if c.Validate() == nil {
			t.Error("invalid configuration accepted")
		}
	}
}
