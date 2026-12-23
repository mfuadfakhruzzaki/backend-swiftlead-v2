package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"errors"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"github.com/swiftlead/backend-swiftlet/pkg/logger"
)

type CommandPublisher interface {
	PublishAudioCommand(string, int) error
	PublishPumpCommand(int) error
}

var ErrAutoMode = errors.New("pump is in AI mode")

// The gateway uses a single shared pump topic. Serialize mode checks,
// publication and timer replacement together, including reconnects.
type AudioService struct {
	mqtt     CommandPublisher
	nodeRepo repository.NodeRepository
	mu       sync.Mutex
	timer    *time.Timer
}

func NewAudioService(client CommandPublisher, repo repository.NodeRepository) *AudioService {
	return &AudioService{mqtt: client, nodeRepo: repo}
}

// ControlAudio sends an audio command to a node via MQTT.
func (s *AudioService) ControlAudio(ctx context.Context, nodeID string, req *models.AudioControlRequest) error {
	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return err
	}
	if !node.HasAudio {
		return fmt.Errorf("node %s does not have audio capability", nodeID)
	}
	switch req.Action {
	case "audio_set_lmb", "audio_set_nest", "call_bird":
	default:
		return fmt.Errorf("invalid audio action: %s", req.Action)
	}
	if req.Value != 0 && req.Value != 1 {
		return fmt.Errorf("value must be 0 or 1")
	}
	if err := s.mqtt.PublishAudioCommand(req.Action, req.Value); err != nil {
		logger.Error("Failed to publish audio command: %v", err)
		return fmt.Errorf("failed to send audio command: %w", err)
	}
	state := req.Value == 1
	switch req.Action {
	case "audio_set_lmb":
		if err := s.nodeRepo.UpdateAudioState(ctx, nodeID, &state, nil); err != nil {
			logger.Warn("Failed to update audio LMB state: %v", err)
		}
	case "audio_set_nest":
		if err := s.nodeRepo.UpdateAudioState(ctx, nodeID, nil, &state); err != nil {
			logger.Warn("Failed to update audio nest state: %v", err)
		}
	case "call_bird":
		if err := s.nodeRepo.UpdateAudioState(ctx, nodeID, &state, &state); err != nil {
			logger.Warn("Failed to update audio state: %v", err)
		}
	}
	logger.Info("Audio command sent: node=%s action=%s value=%d", nodeID, req.Action, req.Value)
	return nil
}

// GetAudioState returns the current audio state for a node.
func (s *AudioService) GetAudioState(ctx context.Context, nodeID string) (*models.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !node.HasAudio {
		return nil, fmt.Errorf("node %s does not have audio capability", nodeID)
	}
	return node, nil
}

// GetPumpNode retrieves a node and validates it has pump capability.
// Used by handlers to check pump_auto_mode before issuing manual commands.
func (s *AudioService) GetPumpNode(ctx context.Context, nodeID string) (*models.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !node.HasPump {
		return nil, fmt.Errorf("node %s does not have pump capability", nodeID)
	}
	return node, nil
}

func (s *AudioService) ControlPump(ctx context.Context, id string, req *models.PumpControlRequest) error {
	return s.controlPump(ctx, id, req, false)
}
func (s *AudioService) ControlPumpAI(ctx context.Context, id string, req *models.PumpControlRequest) error {
	return s.controlPump(ctx, id, req, true)
}
func (s *AudioService) controlPump(ctx context.Context, id string, req *models.PumpControlRequest, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	node, err := s.GetPumpNode(ctx, id)
	if err != nil {
		return err
	}
	if node.PumpAutoMode != auto {
		if auto {
			return nil
		}
		return ErrAutoMode
	}
	if req.Action != "sprayer_set" || (req.Value != 0 && req.Value != 1) {
		return fmt.Errorf("invalid pump command")
	}
	if d := req.DurationSeconds; d != nil && (req.Value != 1 || *d <= 0 || *d > 86400) {
		return fmt.Errorf("invalid pump duration")
	}
	pumps, err := s.nodeRepo.ListAllWithPump(ctx)
	if err != nil {
		return err
	}
	if len(pumps) != 1 || pumps[0].ID != id {
		return fmt.Errorf("shared topic requires exactly one installed pump")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.mqtt.PublishPumpCommand(req.Value); err != nil {
		return fmt.Errorf("publish pump: %w", err)
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if req.DurationSeconds != nil {
		var timer *time.Timer
		timer = time.AfterFunc(time.Duration(*req.DurationSeconds*float64(time.Second)), func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.timer != timer {
				return
			}
			s.timer = nil
			offCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := s.mqtt.PublishPumpCommand(0); err != nil {
				logger.Error("pump auto-off publish failed: %v", err)
				return
			}
			if err := s.nodeRepo.UpdatePumpState(offCtx, id, false); err != nil {
				logger.Error("pump auto-off state failed: %v", err)
			}
		})
		s.timer = timer
	}
	return s.nodeRepo.UpdatePumpState(ctx, id, req.Value == 1)
}

func (s *AudioService) SetPumpAutoMode(ctx context.Context, id string, auto bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.GetPumpNode(ctx, id); err != nil {
		return err
	}
	// A pending safety shutoff stays armed until superseded by a successful command.
	return s.nodeRepo.UpdatePumpAutoMode(ctx, id, auto)
}

// Never restore ON across process restart: an in-memory shutoff may have been lost.
func (s *AudioService) SyncAllPumpStates() {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	nodes, err := s.nodeRepo.ListAllWithPump(ctx)
	if err != nil {
		logger.Error("pump sync: %v", err)
		return
	}
	if len(nodes) != 1 || nodes[0].ESP32UID == nil || strings.TrimSpace(*nodes[0].ESP32UID) == "" {
		return
	}
	if err := s.mqtt.PublishPumpCommand(0); err != nil {
		logger.Error("pump sync failed: %v", err)
		return
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if err := s.nodeRepo.UpdatePumpState(ctx, nodes[0].ID, false); err != nil {
		logger.Error("pump state sync failed: %v", err)
	}
}
