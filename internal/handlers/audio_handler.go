package handlers

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"github.com/swiftlead/backend-swiftlet/internal/services"
	"github.com/swiftlead/backend-swiftlet/pkg/response"
)

// AudioHandler handles audio control endpoints
type AudioHandler struct {
	audioService *services.AudioService
}

func NewAudioHandler(audioService *services.AudioService) *AudioHandler {
	return &AudioHandler{audioService: audioService}
}

// ControlAudio handles PATCH /nodes/{node_id}/audio
func (h *AudioHandler) ControlAudio(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "node_id")

	var input struct {
		Action string `json:"action"`
		Value  *int   `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Value == nil || (*input.Value != 0 && *input.Value != 1) || (input.Action != "audio_set_lmb" && input.Action != "audio_set_nest" && input.Action != "call_bird") {
		response.BadRequest(w, "Invalid request body")
		return
	}

	req := models.AudioControlRequest{Action: input.Action, Value: *input.Value}
	if err := h.audioService.ControlAudio(r.Context(), nodeID, &req); err != nil {
		if err == repository.ErrNodeNotFound {
			response.NotFound(w, "Node not found")
		} else {
			response.InternalError(w, err.Error())
		}
		return
	}

	response.Success(w, "Audio command sent", nil)
}

// GetAudioState handles GET /nodes/{node_id}/audio
func (h *AudioHandler) GetAudioState(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "node_id")

	node, err := h.audioService.GetAudioState(r.Context(), nodeID)
	if err != nil {
		if err == repository.ErrNodeNotFound {
			response.NotFound(w, "Node not found")
		} else {
			response.InternalError(w, err.Error())
		}
		return
	}

	response.Success(w, "", map[string]interface{}{
		"node_id":          node.ID,
		"has_audio":        node.HasAudio,
		"state_audio_lmb":  node.StateAudioLMB,
		"state_audio_nest": node.StateAudioNest,
	})
}

// ControlPump handles PATCH /nodes/{node_id}/pump
// Body: {"action":"sprayer_set","value":0|1,"duration_seconds":N}
// Requires pump to be in manual mode (pump_auto_mode=false).
// If AI mode is active, returns 409 Conflict — user must disable AI mode first
// via PATCH /nodes/{node_id}/pump/mode.
func (h *AudioHandler) ControlPump(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "node_id")

	var input struct {
		Action   string   `json:"action"`
		Value    *int     `json:"value"`
		Duration *float64 `json:"duration_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Action != "sprayer_set" || input.Value == nil || (*input.Value != 0 && *input.Value != 1) || (input.Duration != nil && (*input.Value != 1 || *input.Duration <= 0 || *input.Duration > 86400)) {
		response.BadRequest(w, "Invalid request body")
		return
	}

	// Check if pump is in AI mode — reject manual commands if so
	req := models.PumpControlRequest{Action: input.Action, Value: *input.Value, DurationSeconds: input.Duration}
	node, err := h.audioService.GetPumpNode(r.Context(), nodeID)
	if err != nil {
		if err == repository.ErrNodeNotFound {
			response.NotFound(w, "Node not found")
		} else {
			response.InternalError(w, err.Error())
		}
		return
	}
	if node.PumpAutoMode {
		response.Conflict(w, "Pump is in AI mode. Disable AI mode first via PATCH /nodes/{node_id}/pump/mode")
		return
	}

	if err := h.audioService.ControlPump(r.Context(), nodeID, &req); err != nil {
		if err == services.ErrAutoMode {
			response.Conflict(w, err.Error())
			return
		}
		if err == repository.ErrNodeNotFound {
			response.NotFound(w, "Node not found")
		} else {
			response.InternalError(w, err.Error())
		}
		return
	}

	response.Success(w, "Pump command sent", nil)
}

// TogglePumpMode handles PATCH /nodes/{node_id}/pump/mode
// Body: {"auto_mode": true|false}
// true  → AI engine controls the pump (default)
// false → Manual override; AI automation suspended
func (h *AudioHandler) TogglePumpMode(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "node_id")

	var req struct {
		AutoMode *bool `json:"auto_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AutoMode == nil {
		response.BadRequest(w, "Invalid request body")
		return
	}

	if err := h.audioService.SetPumpAutoMode(r.Context(), nodeID, *req.AutoMode); err != nil {
		if err == repository.ErrNodeNotFound {
			response.NotFound(w, "Node not found")
		} else {
			response.InternalError(w, err.Error())
		}
		return
	}

	msg := "Pump switched to manual mode (AI automation suspended)"
	if *req.AutoMode {
		msg = "Pump switched to auto mode (AI engine active)"
	}
	response.Success(w, msg, map[string]bool{"auto_mode": *req.AutoMode})
}
