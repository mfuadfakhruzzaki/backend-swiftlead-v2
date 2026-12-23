package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecisionStub(t *testing.T) {
	for _, body := range []string{`{"sprayer_on":true,"grade":"A"}`, `{"sprayer_on":false}`, `{}`, `null`} {
		stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var input map[string]any
			if r.URL.Path != "/v2/decide" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&input) != nil || input["node_id"] != "sim" || input["humidity_rh"] != 75.2 {
				t.Error("invalid request")
			}
			fmt.Fprint(w, body)
		}))
		d, err := NewClient(stub.URL, 2, true).DecideRealtime(context.Background(), "sim", 28.5, 75.2, 0.15)
		stub.Close()
		switch body {
		case `{}`, `null`:
			if err == nil || d != nil {
				t.Error("missing decision must not turn off a pump")
			}
		default:
			if err != nil || d == nil || d.SprayerOn != (body != `{"sprayer_on":false}`) {
				t.Errorf("decision %+v: %v", d, err)
			}
		}
	}
}
