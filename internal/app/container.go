package app

import (
	"database/sql"

	"github.com/swiftlead/backend-swiftlet/internal/ai"
	"github.com/swiftlead/backend-swiftlet/internal/config"
	"github.com/swiftlead/backend-swiftlet/internal/handlers"
	"github.com/swiftlead/backend-swiftlet/internal/mqtt"
	"github.com/swiftlead/backend-swiftlet/internal/repository"
	"github.com/swiftlead/backend-swiftlet/internal/services"
	"github.com/swiftlead/backend-swiftlet/internal/storage"
	"github.com/swiftlead/backend-swiftlet/internal/websocket"
)

// Container holds all application dependencies
type Container struct {
	Config *config.Config
	DB     *sql.DB

	// Storage
	Storage *storage.MinIOClient

	// MQTT
	MQTT *mqtt.Client

	// AI
	AI *ai.Client

	// Repositories
	UserRepo           repository.UserRepository
	RBWRepo            repository.RBWRepository
	NodeRepo           repository.NodeRepository
	SensorRepo         repository.SensorRepository
	TelemetryRepo      repository.TelemetryRepository
	AlertRepo          repository.AlertRepository
	HarvestRepo        repository.HarvestRepository
	ServiceRequestRepo repository.ServiceRequestRepository
	TransactionRepo    repository.TransactionRepository

	// Services
	UserService           *services.UserService
	RBWService            *services.RBWService
	NodeService           *services.NodeService
	SensorService         *services.SensorService
	AlertService          *services.AlertService
	TelemetryService      *services.TelemetryService
	HarvestService        *services.HarvestService
	ServiceRequestService *services.ServiceRequestService
	TransactionService    *services.TransactionService
	AudioService          *services.AudioService
	SensorTrendCalculator *services.SensorTrendCalculator
	NodeMonitorService    *services.NodeMonitorService

	// Handlers
	AuthHandler           *handlers.AuthHandler
	UserHandler           *handlers.UserHandler
	RBWHandler            *handlers.RBWHandler
	NodeHandler           *handlers.NodeHandler
	SensorHandler         *handlers.SensorHandler
	AlertHandler          *handlers.AlertHandler
	HarvestHandler        *handlers.HarvestHandler
	ServiceRequestHandler *handlers.ServiceRequestHandler
	TransactionHandler    *handlers.TransactionHandler
	UploadHandler         *handlers.UploadHandler
	AudioHandler          *handlers.AudioHandler
	AIHandler             *handlers.AIHandler

	// WebSocket
	WSHub     *websocket.Hub
	WSHandler *websocket.Handler
}

// NewContainer creates and wires all dependencies
func NewContainer(cfg *config.Config, db *sql.DB) *Container {
	c := &Container{
		Config: cfg,
		DB:     db,
	}

	// Initialize repositories
	c.UserRepo = repository.NewUserRepository(db)
	c.RBWRepo = repository.NewRBWRepository(db)
	c.NodeRepo = repository.NewNodeRepository(db)
	c.SensorRepo = repository.NewSensorRepository(db)
	c.TelemetryRepo = repository.NewTelemetryRepository(db)
	c.AlertRepo = repository.NewAlertRepository(db)
	c.HarvestRepo = repository.NewHarvestRepository(db)
	c.ServiceRequestRepo = repository.NewServiceRequestRepository(db)
	c.TransactionRepo = repository.NewTransactionRepository(db)

	// Initialize AI client
	c.AI = ai.NewClient(cfg.AIEngineURL, cfg.AIEngineTimeout, cfg.AIEngineEnabled)

	// Initialize MQTT client
	c.MQTT = mqtt.NewClient(cfg)

	// Initialize WebSocket hub (before services, so Hub can be injected)
	c.WSHub = websocket.NewHub()
	c.WSHandler = websocket.NewHandler(c.WSHub, cfg)
	go c.WSHub.Run()

	// Initialize services.
	// Order matters: AudioService must be created before TelemetryService because
	// TelemetryService holds a reference to AudioService for AI-driven pump actuation.
	c.UserService = services.NewUserService(c.UserRepo, cfg.JWTSecret, cfg.JWTExpirationHours)
	c.RBWService = services.NewRBWService(c.RBWRepo)
	c.NodeService = services.NewNodeService(c.NodeRepo)
	c.SensorService = services.NewSensorService(c.SensorRepo)
	c.AlertService = services.NewAlertService(c.AlertRepo)
	c.AudioService = services.NewAudioService(c.MQTT, c.NodeRepo)
	c.TelemetryService = services.NewTelemetryService(c.NodeRepo, c.SensorRepo, c.TelemetryRepo, c.AlertRepo, c.AI, cfg, c.WSHub, c.AudioService)
	c.HarvestService = services.NewHarvestService(c.HarvestRepo, c.AI)
	c.ServiceRequestService = services.NewServiceRequestService(c.ServiceRequestRepo)
	c.TransactionService = services.NewTransactionService(c.TransactionRepo)
	c.SensorTrendCalculator = services.NewSensorTrendCalculator(c.TelemetryRepo)
	c.NodeMonitorService = services.NewNodeMonitorService(c.NodeRepo, c.AlertRepo, c.WSHub, cfg)
	c.TelemetryService.RBWs = c.RBWRepo
	c.NodeMonitorService.RBWs = c.RBWRepo
	c.NodeMonitorService.Start()

	// Set MQTT handler and register the pump state-sync callback so hardware that
	// restarts while the broker is unreachable re-converges on reconnect.
	c.MQTT.SetHandler(c.TelemetryService.ProcessSensorPayload)
	c.MQTT.SetStateSyncCallback(c.AudioService.SyncAllPumpStates)

	// Initialize handlers
	c.AuthHandler = handlers.NewAuthHandler(c.UserService)
	c.UserHandler = handlers.NewUserHandler(c.UserService)
	c.RBWHandler = handlers.NewRBWHandler(c.RBWService)
	c.NodeHandler = handlers.NewNodeHandler(c.NodeService, c.SensorService, c.RBWService)
	c.SensorHandler = handlers.NewSensorHandler(c.SensorService, c.TelemetryService, c.SensorTrendCalculator)
	c.AlertHandler = handlers.NewAlertHandler(c.AlertService)
	access := handlers.SiteAccess{Sites: c.RBWService, Nodes: c.NodeService}
	c.HarvestHandler = handlers.NewHarvestHandler(c.HarvestService, access)
	c.ServiceRequestHandler = handlers.NewServiceRequestHandler(c.ServiceRequestService, access)
	c.TransactionHandler = handlers.NewTransactionHandler(c.TransactionService, access)
	c.AudioHandler = handlers.NewAudioHandler(c.AudioService)
	c.AIHandler = handlers.NewAIHandler(c.AI, c.SensorService, c.TelemetryService, c.NodeService)

	return c
}

// InitStorage initializes MinIO storage (optional, may fail)
func (c *Container) InitStorage() error {
	s, err := storage.NewMinIOClient(c.Config)
	if err != nil {
		return err
	}
	c.Storage = s
	// Initialize upload handler after storage is ready
	c.UploadHandler = handlers.NewUploadHandler(s, c.UserService, c.RBWService, c.Config)
	return nil
}

// ConnectMQTT connects to MQTT broker (optional, may fail)
func (c *Container) ConnectMQTT() error {
	return c.MQTT.Connect()
}

// Close cleans up resources
func (c *Container) Close() {
	if c.NodeMonitorService != nil {
		c.NodeMonitorService.Stop()
	}
	if c.MQTT != nil {
		c.MQTT.Disconnect()
	}
}
