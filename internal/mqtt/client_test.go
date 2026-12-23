package mqtt

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestGatewayPayload(t *testing.T) {
	b, err := os.ReadFile("testdata/gateway.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1798060000, 0)
	prefix := "swiftlead/tel"
	topic := prefix + "/02:00:00:00:00:01"
	p, err := parseTelemetry(prefix, topic, b, now)
	if err != nil || p.Temp != 28.5 || p.Humidity != 75.2 || p.Ammonia != 0.15 || p.RSSI != -62 || p.Seq != 123 || p.Timestamp != 1798060000 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err = parseTelemetry(prefix, topic+"2", b, now); err == nil {
		t.Error("accepted UID mismatch")
	}
	if _, err := parseTelemetry(prefix, topic, b, now.Add(-301*time.Second)); err == nil {
		t.Error("accepted future timestamp")
	}
	for _, bad := range []string{"{", `null`, `{}`, strings.Replace(string(b), "75.20", "101", 1), strings.Replace(string(b), "0.15", "null", 1), strings.Replace(string(b), "temp", "absent", 1), strings.Replace(string(b), "28.50", "-999", 1), strings.Replace(string(b), "1798060000", "1798060000000", 1), strings.Repeat(" ", 4097)} {
		if _, err := parseTelemetry(prefix, topic, []byte(bad), now); err == nil {
			t.Errorf("accepted invalid payload %.120s", bad)
		}
	}
}
