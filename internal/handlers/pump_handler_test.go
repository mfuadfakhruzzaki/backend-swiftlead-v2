package handlers

import (
	"bytes"
	"context"
	"encoding/json"

	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"github.com/swiftlead/backend-swiftlet/internal/services"
)

// --- Mock NodeRepository for handler tests ---

type mockNodeRepo struct {
	nodes map[string]*models.Node
}

func newMockNodeRepo() *mockNodeRepo {
	return &mockNodeRepo{nodes: make(map[string]*models.Node)}
}

func (m *mockNodeRepo) addNode(node *models.Node) {
	m.nodes[node.ID] = node
}

func (m *mockNodeRepo) GetByID(ctx context.Context, id string) (*models.Node, error) {
	if node, ok := m.nodes[id]; ok {
		return node, nil
	}
	return nil, repository.ErrNodeNotFound
}

func (m *mockNodeRepo) UpdatePumpState(ctx context.Context, id string, pumpState bool) error {
	if node, ok := m.nodes[id]; ok {
		node.StatePump = &pumpState
		return nil
	}
	return repository.ErrNodeNotFound
}

func (m *mockNodeRepo) UpdatePumpAutoMode(ctx context.Context, id string, autoMode bool) error {
	if node, ok := m.nodes[id]; ok {
		node.PumpAutoMode = autoMode
		return nil
	}
	return repository.ErrNodeNotFound
}

// Unused interface stubs
func (m *mockNodeRepo) Create(ctx context.Context, node *models.Node) error { return nil }
func (m *mockNodeRepo) GetByESP32UID(ctx context.Context, esp32UID string) (*models.Node, error) {
	return nil, repository.ErrNodeNotFound
}
func (m *mockNodeRepo) Update(ctx context.Context, node *models.Node) error { return nil }
func (m *mockNodeRepo) Delete(ctx context.Context, id string) error         { return nil }
func (m *mockNodeRepo) ListByRBW(ctx context.Context, rbwID string, limit, offset int) ([]*models.Node, int, error) {
	return nil, 0, nil
}
func (m *mockNodeRepo) UpdateStatus(ctx context.Context, id, status string) error { return nil }
func (m *mockNodeRepo) UpdateLastSeen(ctx context.Context, id string) error       { return nil }
func (m *mockNodeRepo) GetGatewayByRBW(ctx context.Context, rbwID string) (*models.Node, error) {
	return nil, nil
}
func (m *mockNodeRepo) UpdateAudioState(ctx context.Context, id string, lmbState, nestState *bool) error {
	return nil
}
func (m *mockNodeRepo) UpdateLastSeenByRBWAndTypes(ctx context.Context, rbwID string, nodeTypes []string) error {
	return nil
}
func (m *mockNodeRepo) ListStale(ctx context.Context, olderThan time.Time) ([]*models.Node, error) {
	return nil, nil
}
func (m *mockNodeRepo) GetPumpNodesByRBW(ctx context.Context, rbwID string) ([]*models.Node, error) {
	return nil, nil
}
func (m *mockNodeRepo) ListAllWithPump(ctx context.Context) ([]*models.Node, error) {
	var out []*models.Node
	for _, n := range m.nodes {
		if n.HasPump {
			out = append(out, n)
		}
	}
	return out, nil
}

type capturedCommands struct{ values []int }

func (p *capturedCommands) PublishPumpCommand(v int) error {
	p.values = append(p.values, v)
	return nil
}
func (p *capturedCommands) PublishAudioCommand(string, int) error { return nil }
func withChiURLParam(r *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, value)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

// --- Tests for ControlPump handler ---

func TestControlPump_RejectsWhenAIModeActive(t *testing.T) {
	repo := newMockNodeRepo()
	repo.addNode(&models.Node{
		ID:           "pump-1",
		HasPump:      true,
		PumpAutoMode: true, // AI mode active
	})

	// Create AudioService with nil mqtt (we won't reach MQTT publish)
	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpControlRequest{
		Action: "sprayer_set",
		Value:  1,
	})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/pump-1/pump", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "pump-1")
	w := httptest.NewRecorder()

	handler.ControlPump(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("Expected 409 Conflict when AI mode active, got %d", w.Code)
	}

	// Verify the response body contains the expected message
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	msg, _ := resp["message"].(string)
	if msg == "" {
		t.Error("Expected error message in response")
	}

	// Verify pump_auto_mode was NOT changed
	node, _ := repo.GetByID(context.Background(), "pump-1")
	if !node.PumpAutoMode {
		t.Error("pump_auto_mode should NOT have been changed by rejected request")
	}
}

func TestControlPump_ExecutesWhenManualMode(t *testing.T) {
	repo := newMockNodeRepo()
	pumpOff := false
	repo.addNode(&models.Node{
		ID:           "pump-1",
		HasPump:      true,
		PumpAutoMode: false, // Manual mode
		StatePump:    &pumpOff,
	})

	pub := &capturedCommands{}
	audioSvc := services.NewAudioService(pub, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpControlRequest{
		Action: "sprayer_set",
		Value:  1,
	})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/pump-1/pump", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "pump-1")
	w := httptest.NewRecorder()

	handler.ControlPump(w, req)
	if w.Code != 200 || len(pub.values) != 1 || pub.values[0] != 1 || !*repo.nodes["pump-1"].StatePump {
		t.Fatalf("status=%d commands=%v", w.Code, pub.values)
	}
}

func TestControlPump_NotFound(t *testing.T) {
	repo := newMockNodeRepo()
	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpControlRequest{
		Action: "sprayer_set",
		Value:  1,
	})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/nonexistent/pump", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "nonexistent")
	w := httptest.NewRecorder()

	handler.ControlPump(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected 404 for nonexistent node, got %d", w.Code)
	}
}

func TestControlPump_NoPumpCapability(t *testing.T) {
	repo := newMockNodeRepo()
	repo.addNode(&models.Node{
		ID:           "nest-1",
		HasPump:      false, // No pump
		PumpAutoMode: false,
	})

	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpControlRequest{
		Action: "sprayer_set",
		Value:  1,
	})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/nest-1/pump", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "nest-1")
	w := httptest.NewRecorder()

	handler.ControlPump(w, req)

	// GetPumpNode returns error for node without pump capability
	// Handler should return 500 (internal error)
	if w.Code == http.StatusConflict {
		t.Error("Should NOT return 409 for node without pump capability")
	}
	if w.Code == http.StatusOK {
		t.Error("Should NOT return 200 for node without pump capability")
	}
	if w.Code != http.StatusInternalServerError {
		t.Errorf("Expected 500 for node without pump, got %d", w.Code)
	}
}

// --- Tests for TogglePumpMode handler ---

func TestTogglePumpMode_ToManual(t *testing.T) {
	repo := newMockNodeRepo()
	repo.addNode(&models.Node{
		ID:           "pump-1",
		HasPump:      true,
		PumpAutoMode: true,
	})

	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpModeRequest{AutoMode: false})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/pump-1/pump/mode", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "pump-1")
	w := httptest.NewRecorder()

	handler.TogglePumpMode(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200 for mode toggle, got %d. Body: %s", w.Code, w.Body.String())
	}

	// Verify mode was updated
	node, _ := repo.GetByID(context.Background(), "pump-1")
	if node.PumpAutoMode {
		t.Error("Expected pump_auto_mode to be false after toggle")
	}
}

func TestTogglePumpMode_ToAI(t *testing.T) {
	repo := newMockNodeRepo()
	repo.addNode(&models.Node{
		ID:           "pump-1",
		HasPump:      true,
		PumpAutoMode: false,
	})

	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpModeRequest{AutoMode: true})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/pump-1/pump/mode", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "pump-1")
	w := httptest.NewRecorder()

	handler.TogglePumpMode(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200 for mode toggle, got %d. Body: %s", w.Code, w.Body.String())
	}

	// Verify mode was updated
	node, _ := repo.GetByID(context.Background(), "pump-1")
	if !node.PumpAutoMode {
		t.Error("Expected pump_auto_mode to be true after toggle")
	}
}

func TestTogglePumpMode_NotFound(t *testing.T) {
	repo := newMockNodeRepo()
	audioSvc := services.NewAudioService(nil, repo)
	handler := NewAudioHandler(audioSvc)

	body, _ := json.Marshal(models.PumpModeRequest{AutoMode: false})

	req := httptest.NewRequest(http.MethodPatch, "/nodes/nonexistent/pump/mode", bytes.NewReader(body))
	req = withChiURLParam(req, "node_id", "nonexistent")
	w := httptest.NewRecorder()

	handler.TogglePumpMode(w, req)

	if w.Code != 404 {
		t.Fatalf("expected 404 got %d", w.Code)
	}
}
func TestMissingPumpInput(t *testing.T) {
	h := NewAudioHandler(nil)
	for _, payload := range []string{`{}`, `{"action":"sprayer_set"}`, `{"action":"bad","value":1}`, `{"action":"sprayer_set","value":0,"duration_seconds":5}`} {
		w := httptest.NewRecorder()
		h.ControlPump(w, httptest.NewRequest("PATCH", "/", bytes.NewBufferString(payload)))
		if w.Code != 400 {
			t.Fatalf("bad input: %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.TogglePumpMode(w, httptest.NewRequest("PATCH", "/", bytes.NewBufferString(`{}`)))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
