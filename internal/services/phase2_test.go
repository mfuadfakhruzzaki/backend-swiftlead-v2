package services

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/swiftlead/backend-swiftlet/internal/ai"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type requests struct {
	repository.ServiceRequestRepository
	record models.ServiceRequest
	writes int
}

func (q *requests) GetByID(context.Context, string) (*models.ServiceRequest, error) {
	copy := q.record
	return &copy, nil
}
func (q *requests) Update(_ context.Context, sr *models.ServiceRequest) error {
	q.record = *sr
	q.writes++
	return nil
}
func TestServicePermissions(t *testing.T) {
	tech := "assigned"
	for _, tc := range []struct {
		id, role, status string
		ok               bool
	}{{"owner", "farmer", "pending", true}, {"owner", "farmer", "approved", false}, {"other", "farmer", "cancelled", false}, {tech, "technician", "resolved", true}, {tech, "technician", "approved", false}, {"other", "technician", "in_progress", false}, {"lead", "admin", "approved", true}} {
		q := &requests{record: models.ServiceRequest{RequestBy: "owner", AssignedTo: &tech}}
		_, err := NewServiceRequestService(q).Update(context.Background(), "id", &models.UpdateServiceRequestRequest{Status: &tc.status}, tc.id, tc.role)
		if tc.ok != (err == nil) || tc.ok != (q.writes == 1) {
			t.Errorf("%+v: %v writes=%d", tc, err, q.writes)
		}
		if tc.ok && tc.status == "approved" && (q.record.ApprovedBy == nil || *q.record.ApprovedBy != tc.id) {
			t.Error("missing approval identity")
		}
	}
}

type harvestStore struct {
	repository.HarvestRepository
	last    *models.Harvest
	failure error
	writes  int
}

func (h *harvestStore) GetLastHarvest(context.Context, string, int) (*models.Harvest, error) {
	return h.last, h.failure
}
func (h *harvestStore) Create(_ context.Context, _ *models.Harvest) error { h.writes++; return nil }
func TestHarvestGradeAndCycle(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ai.GradePredictionRequest
		if r.URL.Path != "/v1/predict-nest-grade" || json.NewDecoder(r.Body).Decode(&req) != nil || req.WeightKg != 1.5 || req.NestsCount != 8 || req.FloorNo != 2 || req.DaysSinceHarvest == nil || *req.DaysSinceHarvest != 3 {
			t.Error("grade features missing")
		}
		w.Write([]byte(`{"predicted_grade":"bagus","confidence":0.9}`))
	}))
	defer stub.Close()
	now := time.Now()
	q := &harvestStore{last: &models.Harvest{HarvestedAt: now.Add(-72 * time.Hour)}}
	svc := NewHarvestService(q, ai.NewClient(stub.URL, 2, true))
	weight := 1.5
	req := &models.CreateHarvestRequest{RBWID: "site", FloorNo: 2, NestsCount: 8, WeightKg: &weight, HarvestedAt: now}
	h, err := svc.Create(context.Background(), "owner", req)
	if err != nil || h.Grade == nil || *h.Grade != "good" || h.CycleDays == nil || *h.CycleDays != 3 {
		t.Fatalf("%+v %v", h, err)
	}
	q.failure = errors.New("query failed")
	if _, err := svc.Create(context.Background(), "owner", req); !errors.Is(err, q.failure) || q.writes != 1 {
		t.Fatal("created harvest after failed lookup")
	}
}

type failingPublisher struct{ capturedCommands }

func (p *failingPublisher) PublishPumpCommand(int) error { return errors.New("disconnected") }
func TestPumpFailsClosed(t *testing.T) {
	repo := NewMockNodeRepository()
	repo.AddNode(&models.Node{ID: "p", HasPump: true})
	ctx := context.Background()
	svc := NewAudioService(&failingPublisher{}, repo)
	req := &models.PumpControlRequest{Action: "sprayer_set", Value: 1}
	if svc.ControlPump(ctx, "p", req) == nil || len(repo.PumpStateUpdates) != 0 {
		t.Fatal("state recorded for failed publication")
	}
	pub := &capturedCommands{}
	svc = NewAudioService(pub, repo)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(svc.ControlPump(cancelled, "p", req), context.Canceled) || len(pub.values) != 0 {
		t.Fatal("published after cancellation")
	}
	svc.SyncAllPumpStates()
	if len(pub.values) != 1 || pub.values[0] != 0 || len(repo.PumpStateUpdates) != 1 || repo.PumpStateUpdates[0].State {
		t.Fatal("missing safety OFF")
	}
}
func TestUserLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := NewMockUserRepository()
	svc := NewUserService(repo, uuid.NewString(), 1)
	first := uuid.NewString() + "Az9!"
	second := uuid.NewString() + "Bz8!"
	req := models.RegisterRequest{Name: "Example", Email: "sim@example.invalid", Password: first}
	user, err := svc.PublicRegister(ctx, &req)
	if err != nil || user.Role != "farmer" || user.PasswordHash == first {
		t.Fatal("registration contract")
	}
	if _, _, err = svc.Login(ctx, req.Email, second); err != ErrInvalidCredentials {
		t.Fatal("wrong password accepted")
	}
	if err = svc.ChangePassword(ctx, user.ID, first, second); err != nil {
		t.Fatal(err)
	}
	if tok, _, err := svc.Login(ctx, req.Email, second); err != nil || tok == "" {
		t.Fatal("changed password rejected")
	}
}

func TestTimedPumpShutoff(t *testing.T) {
	repo := NewMockNodeRepository()
	repo.AddNode(&models.Node{ID: "p", HasPump: true})
	pub := &capturedCommands{}
	svc := NewAudioService(pub, repo)
	d := 0.015
	if err := svc.ControlPump(context.Background(), "p", &models.PumpControlRequest{Action: "sprayer_set", Value: 1, DurationSeconds: &d}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		svc.mu.Lock()
		done := len(pub.values) == 2
		svc.mu.Unlock()
		if done {
			break
		}
		time.Sleep(time.Millisecond)
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	if len(pub.values) != 2 || pub.values[0] != 1 || pub.values[1] != 0 || len(repo.PumpStateUpdates) != 2 || repo.PumpStateUpdates[1].State {
		t.Fatal("timer failed to record OFF after ON")
	}
}
