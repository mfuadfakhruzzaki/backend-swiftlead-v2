package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateAIContract(t *testing.T) {
	responses := map[string]string{"/health": `{"status":"healthy"}`, "/v1/anomaly-detect": `{"is_anomaly":true,"score":0.91}`, "/v1/predict-nest-grade": `{"predicted_grade":"sedang","confidence":0.8}`, "/v1/recommend-pump-action": `{"action":"turn_on","recommended_duration_seconds":90}`, "/v1/push-reading": `{}`, "/v2/decide": `{"grade":"bagus","sprayer_on":true,"anomaly":{"verdict":"normal"},"probabilities":{"bagus":0.95}}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			var payload map[string]interface{}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Error("expected JSON post")
			}
			if r.URL.Path == "/v1/push-reading" && (payload["temperature_c"] != 28.5 || payload["timestamp"] != 100.0) {
				t.Error("wrong units")
			}
		}
		if _, ok := responses[r.URL.Path]; !ok {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, responses[r.URL.Path])
	}))
	defer srv.Close()
	ctx := context.Background()
	c := NewClient(srv.URL, 2, true)
	if v, e := c.HealthCheck(ctx); e != nil || v.Status != "healthy" {
		t.Fatal(e)
	}
	if v, e := c.DetectAnomaly(ctx, &AnomalyRequest{}); e != nil || !v.IsAnomaly {
		t.Fatal(e)
	}
	if v, e := c.PredictGrade(ctx, &GradePredictionRequest{}); e != nil || v.Grade != "medium" {
		t.Fatal(e)
	}
	if v, e := c.PredictPump(ctx, &PumpPredictionRequest{}); e != nil || v.PumpState != "on" || v.DurationMinutes != 1.5 {
		t.Fatal(e)
	}
	ts := 100.
	if e := c.PushReading(ctx, "sim", 28.5, 75.2, 0.15, &ts); e != nil {
		t.Fatal(e)
	}
	if v, e := c.DecideRealtime(ctx, "sim", 28.5, 75.2, 0.15); e != nil || v == nil || v.Grade != "good" || !v.SprayerOn || v.Confidence != 0.95 {
		t.Fatal(e)
	}
	if v, e := c.Analyze(ctx, &AnalyzeRequest{}); e != nil || v == nil || v.GradePrediction.Grade != "good" {
		t.Fatalf("%+v %v", v, e)
	}
}
func TestDecisionFailureDoesNotActuate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	c := NewClient(srv.URL, 1, true)
	ctx := context.Background()
	if decision, _ := c.DecideRealtime(ctx, "sim", 25, 80, 1); decision != nil {
		t.Fatal("decision on service failure")
	}
	health, _ := c.HealthCheck(ctx)
	if health.Status != "unhealthy" {
		t.Fatal(health)
	}
	if x, _ := c.PredictGrade(ctx, &GradePredictionRequest{}); x.Confidence != 0.5 {
		t.Fatal("expected threshold fallback")
	}
}
