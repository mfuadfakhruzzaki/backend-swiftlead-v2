package services

import (
	"context"
	"errors"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"testing"
)

type fixtureNodes struct{ *MockNodeRepository }

func (n fixtureNodes) GetByESP32UID(ctx context.Context, id string) (*models.Node, error) {
	return n.GetByID(ctx, id)
}

type fixtureSensors struct{ repository.SensorRepository }

func (fixtureSensors) ListByNode(context.Context, string) ([]*models.Sensor, error) {
	return []*models.Sensor{{ID: "temp", SensorType: "temp", IsActive: true}, {ID: "skip", SensorType: "humid"}, {ID: "rh", SensorType: "humid", IsActive: true}, {ID: "nh3", SensorType: "ammonia", IsActive: true}}, nil
}

type fixtureReadings struct {
	repository.TelemetryRepository
	written []models.SensorReading
	err     error
}

func (f *fixtureReadings) CreateReading(_ context.Context, r *models.SensorReading) error {
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, *r)
	return nil
}
func TestPersistTelemetry(t *testing.T) {
	n := fixtureNodes{NewMockNodeRepository()}
	n.AddNode(&models.Node{ID: "sim", NodeType: "nest"})
	db := &fixtureReadings{}
	svc := NewTelemetryService(n, fixtureSensors{}, db, nil, nil, nil, nil, nil)
	payload := &models.SensorPayload{ESP32UID: "sim", Temp: 28.5, Humidity: 75.2, Ammonia: 0.15, Timestamp: 1798060000}
	if err := svc.ProcessSensorPayload(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if len(db.written) != 3 {
		t.Fatalf("got %d readings", len(db.written))
	}
	for i, v := range []float64{28.5, 75.2, 0.15} {
		if db.written[i].Value != v || db.written[i].RecordedAt.Unix() != payload.Timestamp || db.written[i].SensorID == "skip" {
			t.Fatal(db.written)
		}
	}
	db.err = errors.New("write failed")
	if !errors.Is(svc.ProcessSensorPayload(context.Background(), payload), db.err) {
		t.Error("write error swallowed")
	}
	payload.ESP32UID = "unknown"
	if !errors.Is(svc.ProcessSensorPayload(context.Background(), payload), repository.ErrNodeNotFound) {
		t.Error("unknown device accepted")
	}
}
