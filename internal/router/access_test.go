package router

import (
	"context"
	"github.com/google/uuid"
	"github.com/swiftlead/backend-swiftlet/internal/app"
	"github.com/swiftlead/backend-swiftlet/internal/auth"
	"github.com/swiftlead/backend-swiftlet/internal/config"
	"github.com/swiftlead/backend-swiftlet/internal/handlers"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"github.com/swiftlead/backend-swiftlet/internal/services"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type sites struct{ repository.RBWRepository }

func (sites) GetByID(_ context.Context, id string) (*models.RBW, error) {
	if id != "home" {
		return nil, repository.ErrRBWNotFound
	}
	return &models.RBW{ID: id, OwnerID: "owner"}, nil
}

type nodes struct{ repository.NodeRepository }

func (nodes) GetByID(_ context.Context, id string) (*models.Node, error) {
	return &models.Node{ID: id, RBWID: "home", HasPump: true, PumpAutoMode: true}, nil
}

type sensors struct{ repository.SensorRepository }

func (sensors) GetByID(_ context.Context, id string) (*models.Sensor, error) {
	return &models.Sensor{ID: id, NodeID: "nest"}, nil
}

type serviceRequests struct {
	repository.ServiceRequestRepository
}

func (serviceRequests) GetByID(_ context.Context, id string) (*models.ServiceRequest, error) {
	tech := "tech"
	return &models.ServiceRequest{ID: id, AssignedTo: &tech, RequestBy: "owner"}, nil
}
func TestHTTPBoundaries(t *testing.T) {
	cfg := &config.Config{JWTSecret: uuid.NewString(), RequestTimeout: time.Second}
	c := &app.Container{RBWRepo: sites{}, NodeRepo: nodes{}, SensorRepo: sensors{}, ServiceRequestRepo: serviceRequests{}}
	c.RBWService = services.NewRBWService(c.RBWRepo)
	c.RBWHandler = handlers.NewRBWHandler(c.RBWService)
	c.NodeService = services.NewNodeService(c.NodeRepo)
	c.NodeHandler = handlers.NewNodeHandler(c.NodeService, nil, c.RBWService)
	c.AudioHandler = handlers.NewAudioHandler(services.NewAudioService(nil, c.NodeRepo))
	c.ServiceRequestHandler = handlers.NewServiceRequestHandler(services.NewServiceRequestService(c.ServiceRequestRepo), handlers.SiteAccess{Sites: c.RBWService, Nodes: c.NodeService})
	c.TransactionHandler = handlers.NewTransactionHandler(nil, handlers.SiteAccess{Sites: c.RBWService, Nodes: c.NodeService})
	c.SensorHandler = handlers.NewSensorHandler(nil, nil, nil)
	router := New(cfg)
	SetupRoutes(router, cfg, c)
	for _, tc := range []struct {
		verb, path, body, subject, role string
		code                            int
	}{
		{"GET", "/health", "", "", "", 200}, {"GET", "/ready", "", "", "", 503}, {"GET", "/api/v1/users/me", "", "", "", 401},
		{"GET", "/api/v1/rbw/home", "", "owner", "farmer", 200}, {"GET", "/api/v1/rbw/home", "", "other", "farmer", 403},
		{"GET", "/api/v1/nodes/nest", "", "owner", "farmer", 200}, {"DELETE", "/api/v1/nodes/nest", "", "other", "farmer", 403},
		{"GET", "/api/v1/sensors/temp/readings", "", "other", "farmer", 403},
		{"POST", "/api/v1/sensors/temp/readings", `{}`, "owner", "farmer", 400},
		{"PATCH", "/api/v1/nodes/pump/pump", `{"action":"sprayer_set","value":1}`, "owner", "farmer", 409},
		{"GET", "/api/v1/service-requests/job", "", "other", "farmer", 404}, {"GET", "/api/v1/service-requests/job", "", "tech", "technician", 200}, {"GET", "/api/v1/service-requests/job", "", "lead", "admin", 200},
		{"PATCH", "/api/v1/service-requests/job", `{"status":"approved"}`, "owner", "farmer", 403},
		{"POST", "/api/v1/transactions", `{"rbw_id":"home"}`, "other", "farmer", 403},
		{"POST", "/api/v1/financial-statements", `{"rbw_id":"home"}`, "other", "farmer", 403},
		{"GET", "/api/v1/users", "", "owner", "farmer", 403}, {"POST", "/api/v1/uploads/avatar", "", "owner", "farmer", 503},
	} {
		req := httptest.NewRequest(tc.verb, tc.path, strings.NewReader(tc.body))
		if tc.subject != "" {
			token, err := auth.GenerateToken(tc.subject, "lab@example.invalid", tc.role, cfg.JWTSecret, 1)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Errorf("%s %s (%s): %d not %d", tc.verb, tc.path, tc.role, w.Code, tc.code)
		}
		if tc.path == "/health" && w.Body.String() != "OK" {
			t.Fatal("changed liveness format")
		}
	}
}
