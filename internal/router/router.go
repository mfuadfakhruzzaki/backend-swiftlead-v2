package router

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/swiftlead/backend-swiftlet/internal/app"
	"github.com/swiftlead/backend-swiftlet/internal/auth"
	"github.com/swiftlead/backend-swiftlet/internal/config"
	"github.com/swiftlead/backend-swiftlet/internal/metrics"
	"github.com/swiftlead/backend-swiftlet/internal/models"
	"github.com/swiftlead/backend-swiftlet/pkg/response"
)

// New creates a new router with middleware
func New(cfg *config.Config) *chi.Mux {
	r := chi.NewRouter()

	// Middleware stack
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	// Do not log query strings: browser WebSocket clients may carry a token.
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(cfg.RequestTimeout))
	r.Use(metrics.PrometheusMiddleware)

	// CORS
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CORSAllowedOrigins,
		AllowedMethods:   cfg.CORSAllowedMethods,
		AllowedHeaders:   cfg.CORSAllowedHeaders,
		AllowCredentials: cfg.CORSAllowCredentials,
		MaxAge:           300,
	}))

	return r
}

// SetupRoutes configures all routes with handlers from container
func SetupRoutes(r *chi.Mux, cfg *config.Config, c *app.Container) {
	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	r.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if c.DB == nil || c.DB.PingContext(ctx) != nil || c.MQTT == nil || !c.MQTT.IsConnected() || (cfg.MinIOEndpoint != "" && c.Storage == nil) {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ready"}`))
	})
	// Prometheus metrics
	r.Handle("/metrics", promhttp.Handler())

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		// Public routes
		r.Group(func(r chi.Router) {
			r.Post("/auth/login", c.AuthHandler.Login)
			r.Post("/auth/register", c.AuthHandler.PublicRegister)
		})

		// Protected routes
		r.Group(func(r chi.Router) {
			r.Use(auth.Middleware(cfg.JWTSecret))

			// Auth routes
			r.Post("/auth/change-password", c.AuthHandler.ChangePassword)

			// User routes
			r.Get("/users/me", c.UserHandler.GetMe)
			r.Patch("/users/me", c.UserHandler.UpdateMe)

			// RBW routes
			r.Route("/rbw", func(r chi.Router) {
				r.Get("/", c.RBWHandler.List)
				r.Post("/", c.RBWHandler.Create)
				r.With(resourceAccess(c)).Get("/{rbw_id}", c.RBWHandler.Get)
				r.With(resourceAccess(c)).Patch("/{rbw_id}", c.RBWHandler.Update)
				r.With(resourceAccess(c)).Delete("/{rbw_id}", c.RBWHandler.Delete)

				// Nested routes
				r.With(resourceAccess(c)).Get("/{rbw_id}/nodes", c.NodeHandler.ListByRBW)
				r.With(resourceAccess(c)).Post("/{rbw_id}/nodes", c.NodeHandler.Create)
				r.With(resourceAccess(c)).Get("/{rbw_id}/alerts", c.AlertHandler.ListByRBW)
				r.With(resourceAccess(c)).Get("/{rbw_id}/harvests", c.HarvestHandler.ListByRBW)
				r.With(resourceAccess(c)).Get("/{rbw_id}/transactions", c.TransactionHandler.ListByRBW)
			})

			// Node routes
			r.Route("/nodes", func(r chi.Router) {
				r.With(resourceAccess(c)).Get("/{node_id}", c.NodeHandler.Get)
				r.With(resourceAccess(c)).Patch("/{node_id}", c.NodeHandler.Update)
				r.With(resourceAccess(c)).Delete("/{node_id}", c.NodeHandler.Delete)
				r.With(resourceAccess(c)).Get("/{node_id}/sensors", c.NodeHandler.ListSensors)
				r.With(resourceAccess(c)).Post("/{node_id}/sensors", c.NodeHandler.CreateSensor)

				// Audio control routes
				r.With(resourceAccess(c)).Get("/{node_id}/audio", c.AudioHandler.GetAudioState)
				r.With(resourceAccess(c)).Patch("/{node_id}/audio", c.AudioHandler.ControlAudio)
				r.With(resourceAccess(c)).Patch("/{node_id}/pump", c.AudioHandler.ControlPump)
				r.With(resourceAccess(c)).Patch("/{node_id}/pump/mode", c.AudioHandler.TogglePumpMode)

				// AI endpoints using real-time sensor data from DB (no body needed)
				r.With(resourceAccess(c)).Post("/{node_id}/ai/analyze", c.AIHandler.AnalyzeNode)
				r.With(resourceAccess(c)).Post("/{node_id}/ai/predict-pump", c.AIHandler.PredictPumpNode)
				r.With(resourceAccess(c)).Post("/{node_id}/ai/predict-grade", c.AIHandler.PredictGradeNode)
				r.With(resourceAccess(c)).Post("/{node_id}/ai/anomaly-detect", c.AIHandler.AnomalyDetectNode)
			})

			// Sensor routes
			r.Route("/sensors", func(r chi.Router) {
				r.With(resourceAccess(c)).Get("/{sensor_id}", c.SensorHandler.Get)
				r.With(resourceAccess(c)).Patch("/{sensor_id}", c.SensorHandler.Update)
				r.With(resourceAccess(c)).Get("/{sensor_id}/readings", c.SensorHandler.GetReadings)
				r.With(resourceAccess(c)).Post("/{sensor_id}/readings", c.SensorHandler.CreateReading)
				r.With(resourceAccess(c)).Get("/{sensor_id}/trend", c.SensorHandler.GetTrend)
			})

			// Alert routes
			r.Route("/alerts", func(r chi.Router) {
				r.Get("/", c.AlertHandler.List)
				r.With(recordAccess(c, "Alert")).Patch("/{alert_id}/read", c.AlertHandler.MarkAsRead)
				r.With(recordAccess(c, "Alert")).Patch("/{alert_id}/resolve", c.AlertHandler.Resolve)
			})

			// Service request routes
			r.Route("/service-requests", func(r chi.Router) {
				r.Get("/", c.ServiceRequestHandler.List)
				r.Post("/", c.ServiceRequestHandler.Create)
				r.With(recordAccess(c, "ServiceRequest")).Get("/{id}", c.ServiceRequestHandler.Get)
				r.With(recordAccess(c, "ServiceRequest")).Patch("/{id}", c.ServiceRequestHandler.Update)
			})

			// Harvest routes (full CRUD)
			r.Route("/harvests", func(r chi.Router) {
				r.Get("/", c.HarvestHandler.List)
				r.Post("/", c.HarvestHandler.Create)
				r.Get("/stats", c.HarvestHandler.GetStats)
				r.With(recordAccess(c, "Harvest")).Get("/{id}", c.HarvestHandler.Get)
				r.With(recordAccess(c, "Harvest")).Patch("/{id}", c.HarvestHandler.Update)
				r.With(recordAccess(c, "Harvest")).Delete("/{id}", c.HarvestHandler.Delete)
			})

			// Transaction routes (full CRUD)
			r.Route("/transactions", func(r chi.Router) {
				r.Post("/", c.TransactionHandler.Create)
				r.With(recordAccess(c, "Transaction")).Get("/{id}", c.TransactionHandler.Get)
				r.With(recordAccess(c, "Transaction")).Patch("/{id}", c.TransactionHandler.Update)
				r.With(recordAccess(c, "Transaction")).Delete("/{id}", c.TransactionHandler.Delete)
			})

			// Transaction category routes
			r.Route("/transaction-categories", func(r chi.Router) {
				r.Get("/", c.TransactionHandler.ListCategories)
			})

			// Financial statement routes
			r.Post("/financial-statements", c.TransactionHandler.GenerateStatement)

			// AI proxy routes
			r.Route("/ai", func(r chi.Router) {
				r.Get("/health", c.AIHandler.HealthCheck)
				r.Post("/predict-grade", c.AIHandler.PredictGrade)
				r.Post("/predict-pump", c.AIHandler.PredictPump)
				r.Post("/analyze", c.AIHandler.Analyze)
				r.Post("/anomaly-detect", c.AIHandler.AnomalyDetect)
			})

			// Upload routes (only if storage is available)
			r.Route("/uploads", func(r chi.Router) {
				r.Post("/avatar", func(w http.ResponseWriter, r *http.Request) {
					if c.UploadHandler == nil {
						http.Error(w, "Storage not available", http.StatusServiceUnavailable)
						return
					}
					c.UploadHandler.UploadAvatar(w, r)
				})
				r.With(resourceAccess(c)).Post("/rbw/{rbw_id}/photo", func(w http.ResponseWriter, r *http.Request) {
					if c.UploadHandler == nil {
						http.Error(w, "Storage not available", http.StatusServiceUnavailable)
						return
					}
					c.UploadHandler.UploadRBWPhoto(w, r)
				})
			})

			// Admin-only routes
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole(models.RoleAdmin))
				r.Get("/users", c.UserHandler.List)
				r.Post("/users", c.UserHandler.Create)
				r.Delete("/users/{id}", c.UserHandler.Delete)
				r.Post("/auth/admin/register", c.AuthHandler.Register)
				r.Post("/auth/forgot-password", c.AuthHandler.ForgotPassword)

				// Admin category management
				r.Post("/transaction-categories", c.TransactionHandler.CreateCategory)
				r.Patch("/transaction-categories/{id}", c.TransactionHandler.UpdateCategory)
				r.Delete("/transaction-categories/{id}", c.TransactionHandler.DeleteCategory)
			})

			// WebSocket route
			r.Get("/ws", c.WSHandler.ServeWS)
			r.Get("/ws/stats", c.WSHandler.Stats)
		})
	})
}

// Resolve ownership from the stored relationship, never from a request body.
func resourceAccess(c *app.Container) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := auth.GetUserFromContext(r.Context())
			if claims == nil {
				http.Error(w, "unauthorized", 401)
				return
			}
			if claims.Role != models.RoleAdmin {
				rbwID, nodeID, sensorID := chi.URLParam(r, "rbw_id"), chi.URLParam(r, "node_id"), chi.URLParam(r, "sensor_id")
				if sensorID != "" {
					sensor, err := c.SensorRepo.GetByID(r.Context(), sensorID)
					if err != nil {
						response.NotFound(w, "Sensor unavailable")
						return
					}
					nodeID = sensor.NodeID
				}
				if nodeID != "" {
					node, err := c.NodeRepo.GetByID(r.Context(), nodeID)
					if err != nil {
						response.NotFound(w, "Node unavailable")
						return
					}
					rbwID = node.RBWID
				}
				if rbwID != "" && !c.RBWService.CheckOwnership(r.Context(), rbwID, claims.UserID, claims.Role) {
					response.Forbidden(w, "Site access denied")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Authorize stored parent relationships before dispatching detail routes.
func recordAccess(c *app.Container, kind string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := auth.GetUserFromContext(r.Context())
			if claims == nil {
				response.Unauthorized(w, "Authentication required")
				return
			}
			if claims.Role == models.RoleAdmin {
				next.ServeHTTP(w, r)
				return
			}
			ctx := r.Context()
			id := chi.URLParam(r, "id")
			site := ""
			allowed := false
			switch kind {
			case "Alert":
				v, err := c.AlertRepo.GetByID(ctx, chi.URLParam(r, "alert_id"))
				if err == nil {
					site = v.RBWID
				}
			case "Harvest":
				v, err := c.HarvestRepo.GetByID(ctx, id)
				if err == nil {
					site = v.RBWID
				}
			case "Transaction":
				v, err := c.TransactionRepo.GetByID(ctx, id)
				if err == nil {
					site = v.RBWID
				}
			case "ServiceRequest":
				v, err := c.ServiceRequestRepo.GetByID(ctx, id)
				if err == nil {
					allowed = (claims.Role == models.RoleFarmer && claims.UserID == v.RequestBy) || (claims.Role == models.RoleTechnician && v.AssignedTo != nil && claims.UserID == *v.AssignedTo)
				}
			}
			if site != "" {
				allowed = c.RBWService.CheckOwnership(ctx, site, claims.UserID, claims.Role)
			}
			if !allowed {
				response.NotFound(w, "Resource unavailable")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
