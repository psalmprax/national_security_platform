package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"national_security_platform/backend/core-api/handlers"
	"national_security_platform/backend/core-api/internal/agency"
	"national_security_platform/backend/core-api/internal/audit"
	"national_security_platform/backend/core-api/internal/config"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
	igrpc "national_security_platform/backend/core-api/internal/grpc"
	"national_security_platform/backend/core-api/internal/identity"
	"national_security_platform/backend/core-api/internal/governance"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/netstatus"
	"national_security_platform/backend/core-api/internal/push"
	"national_security_platform/backend/core-api/internal/rbac"
	"national_security_platform/backend/core-api/internal/security"
	"national_security_platform/backend/core-api/internal/service"
	"national_security_platform/backend/core-api/internal/sse"
	"national_security_platform/backend/core-api/internal/storage"
	"national_security_platform/backend/core-api/internal/telemetry"
	proto "national_security_platform/backend/core-api/pkg"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/riandyrn/otelchi"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
)

type SubmitAlertRequest struct {
	UserID    string  `json:"user_id"`
	AlertType string  `json:"alert_type"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// GPS (default), LAST_KNOWN or UNKNOWN (no fix: stored without a location).
	LocationSource string `json:"location_source,omitempty"`
	Content        string `json:"content"`
}

type Response struct {
	Success    bool   `json:"success"`
	Message    string `json:"message,omitempty"`
	TrackingID string `json:"tracking_id,omitempty"`
	Token      string `json:"token,omitempty"`
}

type OnboardRequest struct {
	UserID      string  `json:"user_id"`
	DeviceHWID  string  `json:"device_hwid"`
	PublicKey   string  `json:"public_key"` // Hex encoded Ed25519 public key
	Signature   string  `json:"signature"`  // Proof of possession: Hex(Sign(DeviceHWID, PrivateKey))
	DeviceModel *string `json:"device_model,omitempty"`
	OSVersion   *string `json:"os_version,omitempty"`
}

type LoginRequest struct {
	PhoneNumber string `json:"phone_number"`
	Password    string `json:"password"`
}

type RequestAccessRequest struct {
	PhoneNumber     string `json:"phone_number"`
	FullName        string `json:"full_name"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	Role            string `json:"role"`
	NIN             string `json:"nin"`
	StateID         string `json:"state_id"`
	LGAID           string `json:"lga_id"`
	AgencyID        string `json:"agency_id,omitempty"`
	Rank            string `json:"rank,omitempty"`
	BadgeNumber     string `json:"badge_number,omitempty"`
	MonarchGrade    string `json:"monarch_grade,omitempty"`
	DomainTerritory string `json:"domain_territory,omitempty"`
}

type VerifyNINRequest struct {
	NIN string `json:"nin"`
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize Telemetry
	shutdown, err := telemetry.InitTracer(ctx)
	if err != nil {
		log.Printf("⚠️  Telemetry initialization failed: %v", err)
	} else {
		defer shutdown(ctx)
	}

	// Production must authenticate to Vault through AppRole. Development may
	// continue with explicitly supplied environment variables.
	production := strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("NODE_ENV")), "production")
	if err := config.InitVault(); err != nil {
		if production { log.Fatalf("Production Vault initialization failed: %v", err) }
		log.Printf("⚠️  Vault initialization failed: %v", err)
	}

	// Inject Vault secrets before validating keys or initializing services.
	for _, key := range []string{"JWT_SECRET", "MASTER_ENCRYPTION_KEY", "NATS_CALLOUT_SEED", "AT_API_KEY", "AT_USERNAME", "EVIDENCE_SIGNING_PRIVATE_KEY", "EVIDENCE_SIGNING_PUBLIC_KEY", "EVIDENCE_SIGNING_KEY_ID"} {
		if val := config.GetSecret(key); val != "" { _ = os.Setenv(key, val) }
	}
	if production {
		for _, key := range []string{"JWT_SECRET", "MASTER_ENCRYPTION_KEY", "DATABASE_URL", "NATS_URL", "NATS_AUTH_URL", "NATS_SYS_URL", "NATS_CALLOUT_SEED", "MINIO_ENDPOINT", "MINIO_APP_USER", "MINIO_APP_PASSWORD", "MINIO_USE_SSL", "ALLOWED_ORIGINS", "EVIDENCE_SIGNING_PRIVATE_KEY", "EVIDENCE_SIGNING_KEY_ID", "DATA_GOVERNANCE_REGISTER_PATH", "DATA_GOVERNANCE_SIGNING_PUBLIC_KEY"} {
			if strings.TrimSpace(os.Getenv(key)) == "" { log.Fatalf("Required production secret %s is missing", key) }
		}
		checkedAt := time.Now().UTC()
		register, err := governance.LoadSignedRegister(
			os.Getenv("DATA_GOVERNANCE_REGISTER_PATH"),
			os.Getenv("DATA_GOVERNANCE_SIGNING_PUBLIC_KEY"),
			checkedAt,
		)
		if err != nil {
			log.Fatalf("Production data governance approval check failed: %v", err)
		}
		governance.RecordStartupCheck(register, checkedAt)
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("MINIO_USE_SSL")), "true") {
			log.Fatalf("MINIO_USE_SSL=true is required in production")
		}
		for _, key := range []string{"NATS_URL", "NATS_AUTH_URL", "NATS_SYS_URL"} {
			if strings.Contains(strings.ToLower(os.Getenv(key)), "change_immediately") {
				log.Fatalf("Unsafe development placeholder detected in %s", key)
			}
		}
		origins := strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",")
		for _, origin := range origins {
			origin = strings.TrimSpace(origin)
			if !strings.HasPrefix(strings.ToLower(origin), "https://") {
				log.Fatalf("Production ALLOWED_ORIGINS must contain only approved HTTPS origins")
			}
		}
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("MQTT_PUBLIC_TLS")), "true") {
			log.Fatalf("MQTT_PUBLIC_TLS=true is required in production")
		}
		mqttHost := strings.TrimSpace(os.Getenv("MQTT_PUBLIC_HOST"))
		if mqttHost == "" || strings.EqualFold(mqttHost, "10.0.2.2") || strings.EqualFold(mqttHost, "localhost") || strings.HasPrefix(mqttHost, "127.") {
			log.Fatalf("A public DNS name or routable MQTT_PUBLIC_HOST is required in production")
		}
	}
	if err := security.ValidateMasterKey(); err != nil {
		log.Fatalf("Encryption key validation failed: %v", err)
	}
	// Reconstruct DATABASE_URL if password is provided
	if pwd := config.GetSecret("DB_PASSWORD"); pwd != "" {
		log.Printf("⚠️  Warning: DB_PASSWORD from Vault detected, but manual reconstruction is deprecated in favor of secure environment variables.")
	}

	// Initialize database
	if err := db.InitDB(); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	if err := db.InitFastPool(); err != nil {
		log.Printf("⚠️ SOS fast lane not opened (SOS reports share the main pool): %v", err)
	}
	db.RegisterPoolMetrics()

	// Run Database Migrations
	if err := db.RunMigrations(); err != nil {
		log.Fatalf("Failed to run database migrations: %v", err)
	}
	if os.Getenv("EVIDENCE_SIGNING_PRIVATE_KEY") != "" || production {
		if err := handlers.InitEvidenceSigningKey(ctx, db.Pool); err != nil {
			if production { log.Fatalf("Evidence signing configuration failed: %v", err) }
			log.Printf("⚠️ Evidence signing is disabled: %v", err)
		}
	}
	initCountry()

	// Role definitions: seed built-in roles on first run, then serve grants from the database.
	rbac.Init(db.Pool)
	if err := rbac.EnsureSystemRoles(context.Background(), db.Pool); err != nil {
		log.Printf("⚠️ Could not seed roles (built-in defaults stay in force): %v", err)
	}
	// Apply each user's current role, clearance and status on every request
	// (cached 30 s) rather than trusting the token until it expires.
	middleware.SessionLookup = func(ctx context.Context, userID string) (middleware.SessionState, error) {
		id, err := uuid.Parse(userID)
		if err != nil {
			return middleware.SessionState{}, middleware.ErrUnknownUser
		}
		lookup := db.GetSessionState
		if middleware.IsFastLane(ctx) {
			lookup = db.GetSessionStateFast
		}
		role, clearance, status, err := lookup(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			return middleware.SessionState{}, middleware.ErrUnknownUser
		}
		return middleware.SessionState{Role: role, Clearance: clearance, Status: status}, err
	}

	// Essential Security Check
	if os.Getenv("JWT_SECRET") == "" {
		log.Fatalf("FATAL ERROR: JWT_SECRET environment variable is not set. Refusing to start in insecure state.")
	}

	// Initialize Redis
	if err := db.InitRedis(); err != nil {
		log.Printf("Failed to initialize Redis (caching disabled): %v", err)
		// We don't fatal here to allow partial functionality if Redis is down
	}

	// Initialize NATS
	if err := mq.InitNATS(); err != nil {
		if production {
			log.Fatalf("Production NATS initialization failed: %v", err)
		}
		log.Printf("⚠️ Warning: Failed to initialize NATS: %v", err)
	}
	defer mq.Close()

	// Start Audit Worker (Background Log Processing)
	go audit.StartAuditWorker(context.Background())

	// Initialize SSE
	sse.Init()

	// Measure the server's uplink (throughput from interface counters, latency
	// and loss from TCP probes). See README "Uplink telemetry" for configuration.
	netstatus.StartUplink(context.Background(), netstatus.UplinkConfigFromEnv())

	// Subscribe to NATS alerts and broadcast to SSE
	go func() {
		err := mq.Subscribe(context.Background(), "alerts.>", func(msg []byte) {
			// Stored content is encrypted; the stream redacts it per subscriber clearance.
			sse.BroadcastAlert(decryptAlertPayload(msg))
		})
		if err != nil {
			log.Printf("Failed to subscribe to alerts: %v", err)
		}
	}()

	// Initialize Intelligence Service gRPC Client
	intelURL := os.Getenv("INTELLIGENCE_SERVICE_URL")
	if intelURL == "" {
		intelURL = "localhost:50051"
	}
	intelClient, err := igrpc.NewIntelligenceClient(intelURL)
	if err != nil {
		if production { log.Fatalf("Production requires a mutually authenticated Intelligence Service connection: %v", err) }
		log.Printf("⚠️ Warning: Failed to initialize Intelligence Service client: %v", err)
	} else {
		defer intelClient.Close()
	}

	// Initialize Storage Provider (MinIO/S3 by default)
	minioEndpoint := os.Getenv("MINIO_ENDPOINT")
	if minioEndpoint == "" {
		minioEndpoint = "minio:9000"
	}
	minioAccessKey := os.Getenv("MINIO_ACCESS_KEY")
	minioSecretKey := os.Getenv("MINIO_SECRET_KEY")
	if production {
		minioAccessKey = os.Getenv("MINIO_APP_USER")
		minioSecretKey = os.Getenv("MINIO_APP_PASSWORD")
		if minioEndpoint == "" || minioAccessKey == "" || minioSecretKey == "" {
			log.Fatal("Production object storage requires an explicit endpoint and application identity")
		}
	}
	if minioAccessKey == "" { minioAccessKey = "minioadmin" }
	if minioSecretKey == "" { minioSecretKey = "minioadmin" }
	minioUseSSL := os.Getenv("MINIO_USE_SSL") == "true"

	storageProvider, err := storage.NewS3Provider(minioEndpoint, minioAccessKey, minioSecretKey, minioUseSSL, "MINIO")
	if err != nil {
		if production { log.Fatalf("Production object storage initialization failed: %v", err) }
		log.Printf("⚠️ Warning: Failed to initialize storage provider: %v", err)
	}

	// SMS for responders: Africa's Talking (parts of Africa), Twilio (most
	// countries) or, unset, logged only.
	smsService, smsName := service.SMSFromEnv()
	log.Printf("📱 [SMS] Provider: %s", smsName)
	alertService := service.NewAlertService(smsService)

	// Messages for app users, then field sensors over MQTT (NATS).
	startInbox()
	startSensorIngest(context.Background(), alertService, intelClient)
	startInbound(alertService, smsService, intelClient)
	startWarnings(ctx)
	startExchange(ctx)
	handlers.OnIncidentCreated = func(id uuid.UUID) { notify(func(ctx context.Context) { notifier.NewIncident(ctx, id) }) }

	h := handlers.NewHandler(db.Pool, log.Default(), storageProvider)

	// Setup Router
	r := chi.NewRouter()

	// OpenTelemetry Middleware
	r.Use(otelchi.Middleware("core-api", otelchi.WithChiRoutes(r)))

	middleware.SecurityStack(r)

	// --- PUBLIC ROUTES ---
	r.Handle("/metrics", promhttp.Handler())

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("National Security Platform - Core API (Golang) is Running!"))
	})

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		status := "OPERATIONAL"
		dependencies := make(map[string]string)

		// 1. Check CockroachDB
		if err := db.Pool.Ping(r.Context()); err != nil {
			dependencies["database"] = "OFFLINE"
			status = "DEGRADED"
		} else {
			dependencies["database"] = "OPERATIONAL"
		}

		// 2. Check Redis
		if db.RedisClient != nil {
			if err := db.RedisClient.Ping(r.Context()).Err(); err != nil {
				dependencies["redis"] = "OFFLINE"
				if status == "OPERATIONAL" {
					status = "DEGRADED"
				}
			} else {
				dependencies["redis"] = "OPERATIONAL"
			}
		} else {
			dependencies["redis"] = "DISABLED"
		}

		// 3. Check NATS
		if mq.NC != nil && mq.NC.IsConnected() {
			dependencies["nats"] = "OPERATIONAL"
		} else {
			dependencies["nats"] = "OFFLINE"
			status = "DEGRADED"
		}

		// 4. Check Intelligence Service (gRPC)
		// Since we don't have a simple Ping in IntelligenceClient yet, we'll check if connection is non-nil
		// In a real scenario, we'd use gRPC health checking
		if intelClient != nil {
			dependencies["intelligence_service"] = "CONNECTED"
		} else {
			dependencies["intelligence_service"] = "DISCONNECTED"
			if status == "OPERATIONAL" {
				status = "DEGRADED"
			}
		}

		resp := map[string]interface{}{
			"status":       status,
			"dependencies": dependencies,
			"timestamp":    time.Now().Format(time.RFC3339),
		}

		w.Header().Set("Content-Type", "application/json")
		if status == "OPERATIONAL" {
			w.WriteHeader(http.StatusOK)
		} else {
			// Still return 200 so the platform doesn't crash, but status indicates degradation
			w.WriteHeader(http.StatusOK)
		}
		json.NewEncoder(w).Encode(resp)
	})

	r.Get("/api/v1/csrf", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Post("/api/v1/auth/login", handleLogin)
	// Server time for sensors without a reliable clock (no sign-in needed).
	r.Get("/api/v1/time", handleTime)
	// The deployment's country, map and area names (no sign-in needed).
	r.Get("/api/v1/deployment", handleDeployment)
	r.Get("/api/v1/deployment/areas", handleDeploymentAreas)
	r.Post("/api/v1/auth/dashboard-login", handleDashboardLogin)
	r.Post("/api/v1/auth/request-access", handleRequestAccess)
	r.Post("/api/v1/auth/logout", handleLogout)

	// Phase 1 Features: Public Endpoints
	handlers.RegisterAnonymousTipRoutes(r, h) // Anonymous tip submission is public
	// Reports by SMS and USSD, from the SMS gateway (token or signature).
	registerInboundRoutes(r)
	// Public warnings in force, and this deployment's CAP feed (public).
	registerPublicWarningRoutes(r)
	// Partner deployments: identity, and their signed messages.
	registerExchangeRoutes(r)

	// Logging & telemetry
	r.Post("/api/v1/logs", handlers.HandleLog)
	r.Post("/api/v1/logs/batch", handlers.HandleLogBatch)

	// --- PROTECTED ROUTES ---
	// Every guard below is a permission (internal/rbac). Roles and their grants are
	// stored in the database and edited from Access control → Roles.
	perm := middleware.RequirePermission
	r.Group(func(r chi.Router) {
		r.Use(middleware.AuthMiddleware)

		r.Get("/api/v1/auth/me", handleMe)
		r.Get("/api/v1/geo/areas", handleGeoAreas)

		// Reporting (mobile app and dashboard)
		r.Post("/api/v1/alerts", func(w http.ResponseWriter, r *http.Request) {
			handleSubmitAlert(w, r, alertService, intelClient)
		})
		r.Post("/api/v1/devices/heartbeat", handleDeviceHeartbeat)
		// The caller's own messages (assignments, report status) and how to
		// receive them live.
		r.Get("/api/v1/inbox", handleListInbox)
		r.Put("/api/v1/me/language", handleSetLanguage)
		r.Delete("/api/v1/auth/device-token", handleRemoveDeviceToken)
		r.Get("/api/v1/inbox/live", handleInboxLive)
		r.Post("/api/v1/inbox/{id}/read", handleReadInbox)

		// Alerts: listing and live feed expose reporter locations.
		r.Group(func(r chi.Router) {
			r.Use(perm("alerts.read"))
			r.Get("/api/v1/events/stream", sse.Stream.HandleEvents)
			r.Get("/api/v1/alerts", handleGetAlerts)
			r.Get("/api/v1/alerts/{alertID}/related", h.GetRelatedAlerts)
			r.Get("/api/v1/alerts/{id}/triangulation", handleGetAlertTriangulation)
			r.Get("/api/v1/system/reports/sector", handleGetSectorReport)
		})
		r.With(perm("alerts.verify")).Post("/api/v1/alerts/{id}/verify", handleVerifyAlert)
		r.With(perm("alerts.classify")).Post("/api/v1/admin/alerts/{id}/classify", handleUpdateAlertClassification)

		// Fleet
		r.With(perm("assets.read", "assets.agency")).Get("/api/v1/assets", agency.ListAssetsHandler)
		r.With(perm("assets.manage")).Post("/api/v1/assets", agency.CreateAssetHandler)
		r.With(perm("assets.dispatch")).Post("/api/v1/assets/{id}/dispatch", agency.DispatchAssetHandler)

		// Missions: commanders see all; agency officers see and progress their own agency's.
		r.With(perm("missions.manage")).Post("/api/v1/missions", handleCreateMission)
		r.With(perm("missions.read", "missions.agency")).Get("/api/v1/missions/active", handleGetActiveMissions)
		r.With(perm("missions.manage", "missions.agency")).Patch("/api/v1/missions/{id}/status", handleUpdateMissionStatus)

		// Feature routes. Each registers its own permission guards (route-level
		// RequirePermission or HasPermission checks inside the handler).
		r.With(perm("public_alerts.broadcast")).Post("/api/v1/public-alerts", handleLegacyPublicAlert)
		r.Get("/api/v1/public-alerts", handleListWarnings)
		r.Get("/api/v1/warnings", handleListWarnings)
		r.With(perm("public_alerts.broadcast")).Post("/api/v1/warnings", handleIssueWarning)
		r.With(perm("public_alerts.broadcast")).Post("/api/v1/warnings/{id}/cancel", handleCancelWarning)
		r.With(perm("public_alerts.broadcast")).Post("/api/v1/cap/ingest", handleCAPIngest)
		registerExchangeOperatorRoutes(r, perm)
		handlers.RegisterSafetyScoreRoutes(r, h)
		handlers.RegisterAdminTipRoutes(r, h)
		handlers.RegisterSOSRoutes(r, h)
		handlers.RegisterTacticalRoutes(r, h)
		handlers.RegisterRiskRoutes(r, db.Pool)
		handlers.RegisterIntelligenceCapabilityRoutes(r, db.Pool)
		handlers.RegisterAgencyRoutes(r, db.Pool)

		// Onboarding (authenticated/verified)
		r.Post("/api/v1/auth/onboard", handleOnboard)
		verifyID := func(w http.ResponseWriter, r *http.Request) { handleVerifyID(w, r, smsService) }
		r.Post("/api/v1/auth/verify-id", verifyID)
		r.Post("/api/v1/auth/verify-nin", verifyID) // older apps
		r.Post("/api/v1/auth/device-token", handleUpdateDeviceToken)
		r.Get("/api/v1/push/config", handlePushConfig)
		r.Post("/api/v1/auth/location", handleUpdateLocation)

		// Media & Evidence
		r.Post("/api/v1/media/upload", h.HandleMediaUpload)
		r.Get("/api/v1/media/access", h.HandleGetMediaDownloadURL)

		// Missing Persons Registry
		r.Get("/api/v1/missing-persons", h.GetMissingPersons)
		r.Post("/api/v1/missing-persons", h.ReportMissingPerson)

		// NDPR Compliance Endpoints
		r.Get("/api/v1/user/export", h.ExportUserData)
		r.Delete("/api/v1/user/delete", h.DeleteUserAccount)

		// Monetization & Subscriptions
		r.Get("/api/v1/subscriptions/status", handlers.GetSubscriptionStatusHandler)
		r.Post("/api/v1/subscriptions/upgrade", handlers.UpgradeSubscriptionHandler)
		r.Post("/api/v1/subscriptions/cancel", func(w http.ResponseWriter, r *http.Request) {
			// Simulated cancel
			respondJSON(w, http.StatusOK, map[string]bool{"success": true})
		})

		// Evidence Ledger (Immutable Chain-Linked Audit)
		handlers.RegisterEvidenceLedgerRoutes(r, db.Pool)

		// Search
		r.With(perm("alerts.read")).Group(func(r chi.Router) { handlers.RegisterSearchRoutes(r, db.Pool) })

		// System: measured health, network, uplink and analysis pipeline
		r.Group(func(r chi.Router) {
			r.Use(perm("system.read"))
			r.Get("/api/v1/system/status", handleSystemStatus)
			r.Get("/api/v1/system/nodes", handleSystemNodes)
			r.Get("/api/v1/system/network", handleNetworkStatus)
			r.Get("/api/v1/system/uplink", handleUplink)
			r.Get("/api/v1/system/pipeline", func(w http.ResponseWriter, r *http.Request) {
				handlePipelineStatus(w, r, intelClient)
			})
			r.Get("/api/v1/system/security-scans", handleGetSecurityScans)
		})

		// Access control
		r.Group(func(r chi.Router) {
			r.Use(perm("users.manage"))
			r.Get("/api/v1/admin/users", handleGetAllUsers)
			r.Post("/api/v1/admin/users/{id}/clearance", handleUpdateUserClearance)
			r.Post("/api/v1/admin/users/{id}/role", handleChangeUserRole)
			r.Post("/api/v1/admin/users/{id}/approve", handleApproveUser)
			r.Post("/api/v1/admin/users/{id}/reject", handleRejectUser)
		})
		r.With(perm("audit.read")).Get("/api/v1/admin/audit-logs", handleGetAuditLogs)
		r.With(perm("users.manage", "roles.manage")).Get("/api/v1/admin/roles", handleListRoles)
		r.With(perm("users.manage", "roles.manage")).Get("/api/v1/admin/permissions", handleListPermissions)
		r.Group(func(r chi.Router) {
			r.Use(perm("roles.manage"))
			r.Post("/api/v1/admin/roles", handleCreateRole)
			r.Put("/api/v1/admin/roles/{name}", handleUpdateRole)
			r.Delete("/api/v1/admin/roles/{name}", handleDeleteRole)
		})

		// Sensor registry
		r.With(perm("sensors.read", "sensors.manage")).Get("/api/v1/sensors", handleListSensors)
		r.With(perm("sensors.read", "sensors.manage")).Get("/api/v1/sensors/{id}/events", handleSensorEvents)
		r.With(perm("sensors.read", "sensors.manage")).Get("/api/v1/sensors/{id}/events/{eventID}/proof", handleSensorEventProof)
		r.With(perm("sensors.read", "sensors.manage")).Get("/api/v1/geofences", handleListGeofences)
		r.Group(func(r chi.Router) {
			r.Use(perm("sensors.manage"))
			r.Post("/api/v1/sensors", handleRegisterSensor)
			r.Patch("/api/v1/sensors/{id}", handleUpdateSensor)
			r.Post("/api/v1/sensors/{id}/rotate-secret", handleRotateSensorSecret)
			r.Post("/api/v1/geofences", handleCreateGeofence)
			r.Delete("/api/v1/geofences/{id}", handleDeleteGeofence)
		})
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// TLS Configuration
	certFile := os.Getenv("TLS_CERT_FILE")
	keyFile := os.Getenv("TLS_KEY_FILE")
	useTLS := certFile != "" && keyFile != ""

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
	}

	if useTLS {
		server.TLSConfig = &tls.Config{
			MinVersion:               tls.VersionTLS13,
			PreferServerCipherSuites: true,
		}
	}

	// Graceful shutdown
	go func() {
		if useTLS {
			log.Printf("🚀 Core API starting on port %s (TLS 1.3 enabled)...", port)
			if err := server.ListenAndServeTLS(certFile, keyFile); err != nil && err != http.ErrServerClosed {
				log.Fatalf("Failed to start TLS server: %v", err)
			}
		} else {
			log.Printf("🚀 Core API starting on port %s (Insecure - TLS disabled)...", port)
			if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("Failed to start server: %v", err)
			}
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// Start gRPC Server
	grpcPort := os.Getenv("GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "50051"
	}
	lis, err := net.Listen("tcp", ":"+grpcPort)
	if err != nil {
		log.Fatalf("failed to listen for gRPC: %v", err)
	}
	grpcServer := grpc.NewServer()
	proto.RegisterCoreServiceServer(grpcServer, &service.GrpcServer{AlertService: alertService})

	go func() {
		log.Printf("📡 gRPC Server starting on port %s...", grpcPort)
		if err := grpcServer.Serve(lis); err != nil {
			log.Fatalf("failed to serve gRPC: %v", err)
		}
	}()

	<-quit

	log.Println("Shutting down servers...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	grpcServer.GracefulStop()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Servers exited")
}

// --- HANDLERS ---

func handleLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	log.Printf("🔐 Mobile Login attempt: phone=%s from client=%s", req.PhoneNumber, r.RemoteAddr)

	user, err := authenticateUser(r.Context(), req.PhoneNumber, req.Password)
	if err != nil {
		log.Printf("❌ Mobile Login failed: %v", err)
		loginRefused(w, err)
		return
	}

	token, err := security.GenerateToken(user.ID, user.Role, user.ClearanceLevel)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Token generation failed"})
		return
	}

	// Set HttpOnly Cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(24 * time.Hour),
		HttpOnly: true,
		Secure:   middleware.SecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	middleware.RefreshCSRFCookie(w, r)

	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Login successful", Token: token})
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	// Clear HttpOnly Cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   middleware.SecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	middleware.RefreshCSRFCookie(w, r)

	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Logged out successfully"})
}

func handleDashboardLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	user, err := authenticateUser(r.Context(), req.PhoneNumber, req.Password)
	if err != nil {
		loginRefused(w, err)
		return
	}

	// Any role that can open at least one workspace may use the dashboard,
	// including custom roles created in Access control. Reporting-only roles
	// (citizens, traditional rulers, officials) use the mobile app.
	if !rbac.HasAnyWorkspace(r.Context(), user.Role) {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "This account has no dashboard access. Use the mobile app to report incidents."})
		return
	}

	token, err := security.GenerateToken(user.ID, user.Role, user.ClearanceLevel)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Token generation failed"})
		return
	}

	// Set HttpOnly Cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "auth_token",
		Value:    token,
		Path:     "/",
		Expires:  time.Now().Add(24 * time.Hour),
		HttpOnly: true,
		Secure:   middleware.SecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	middleware.RefreshCSRFCookie(w, r)

	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Dashboard Access Granted", Token: token})
}

func handleRequestAccess(w http.ResponseWriter, r *http.Request) {
	var req RequestAccessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Internal server error"})
		return
	}

	pwStr := string(hashedPassword)
	fullName := req.FullName

	// The applicant's areas must be this country's own (and the second
	// inside the first); a traditional ruler only where that role is used.
	if err := (geo.Store{Pool: db.Pool}).CheckAreas(r.Context(), deploymentCountry.ISO2, req.StateID, req.LGAID); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Choose your area from this country's list"})
		return
	}
	if req.Role == "TRADITIONAL_RULER" && !geo.TraditionalRulers(deploymentCountry.ISO2) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "This deployment has no traditional-ruler role"})
		return
	}
	// The national ID number, if given, must be in the country's format; it
	// is kept unconfirmed until the register confirms it (verify-id).
	nin := ""
	if scheme := identity.For(deploymentCountry.ISO2); scheme != nil && strings.TrimSpace(req.NIN) != "" {
		n, err := scheme.Validate(req.NIN)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: err.Error()})
			return
		}
		nin = n
	}

	user := &models.User{
		ID:              uuid.New(),
		PhoneNumber:     req.PhoneNumber,
		Email:           optional(req.Email),
		FullName:        &fullName,
		NIN:             optional(nin), // unique: empty must be NULL, not ""
		Role:            req.Role,
		MonarchGrade:    optional(req.MonarchGrade),
		DomainTerritory: optional(req.DomainTerritory),
		Status:          "PENDING",
		PasswordHash:    &pwStr,
		TrustScore:      0.1,
		ClearanceLevel:  "UNCLASSIFIED",
		StateID:         optionalUUID(req.StateID),
		LGAID:           optionalUUID(req.LGAID),
	}

	if err := db.CreateUserRequest(r.Context(), user); err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to submit request: " + err.Error()})
		return
	}

	// The agency the applicant names is recorded but inactive: it only scopes
	// their fleet and mission access once an administrator approves the
	// request (db.ApproveUser), so nobody can self-assign to an agency.
	if agencyID, err := uuid.Parse(req.AgencyID); err == nil {
		if err := db.AddAgencyPersonnel(r.Context(), user.ID, agencyID, req.Rank, "OPERATOR", req.BadgeNumber, false); err != nil {
			log.Printf("Warning: failed to link user to agency during registration: %v", err)
		}
	}

	respondJSON(w, http.StatusCreated, Response{Success: true, Message: "Registration request submitted. Awaiting approval."})
}

func handleGetAlerts(w http.ResponseWriter, r *http.Request) {
	userClearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)
	// Default to UNCLASSIFIED if missing (should be caught by middleware though)
	if userClearance == "" {
		userClearance = "UNCLASSIFIED"
	}
	alerts, err := db.GetRecentAlerts(r.Context(), 50, userClearance)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve alerts"})
		return
	}
	respondJSON(w, http.StatusOK, alerts)
}

func handleSubmitAlert(w http.ResponseWriter, r *http.Request, alertService *service.AlertService, intelClient *igrpc.IntelligenceClient) {
	var req SubmitAlertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	// Strict identity mapping check
	tokenUserID, ok := r.Context().Value(middleware.UserIDKey).(string)
	if ok && tokenUserID != req.UserID {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "Identity mismatch"})
		return
	}

	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid user ID"})
		return
	}

	alert, err := alertService.SubmitAlertFrom(r.Context(), userID, req.AlertType, req.Latitude, req.Longitude, req.LocationSource, req.Content)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to submit alert"})
		return
	}

	if intelClient != nil {
		go intelClient.AnalyzeAlert(context.Background(), alert.ID.String(), req.Content, "en")
	}
	notify(func(ctx context.Context) { notifier.NewIncident(ctx, alert.ID) })

	respondJSON(w, http.StatusCreated, Response{Success: true, Message: "Alert submitted successfully", TrackingID: alert.ID.String()})
}

func handleOnboard(w http.ResponseWriter, r *http.Request) {
	var req OnboardRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request body"})
		return
	}

	// The device is always bound to the authenticated caller. A user_id in the
	// body is accepted only for backwards compatibility and must match the token.
	tokenUserID, _ := r.Context().Value(middleware.UserIDKey).(string)
	userID, err := uuid.Parse(tokenUserID)
	if err != nil || userID == uuid.Nil {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Unauthorized"})
		return
	}
	if req.UserID != "" && req.UserID != tokenUserID {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "Identity mismatch"})
		return
	}
	if req.DeviceHWID == "" {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Missing device_hwid"})
		return
	}

	isValid, err := security.VerifySignature(req.PublicKey, req.DeviceHWID, req.Signature)
	if err != nil || !isValid {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Cryptographic verification failed"})
		return
	}

	device := &models.Device{
		ID: uuid.New(), UserID: userID, HWID: req.DeviceHWID, PublicKey: req.PublicKey,
		DeviceModel: req.DeviceModel, OSVersion: req.OSVersion, Status: "ACTIVE",
	}

	if err := db.RegisterDevice(r.Context(), device); err != nil {
		if errors.Is(err, db.ErrDeviceBoundToAnotherUser) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "Device is already bound to another account"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Internal server error during registration"})
		return
	}

	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Hardware node successfully bound"})
}

func handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	stats, err := db.GetSystemStats(r.Context())
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve stats"})
		return
	}
	respondJSON(w, http.StatusOK, stats)
}

func handleSystemNodes(w http.ResponseWriter, r *http.Request) {
	devices, err := db.GetAllDevices(r.Context())
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve nodes"})
		return
	}
	respondJSON(w, http.StatusOK, devices)
}

func handleGetSecurityScans(w http.ResponseWriter, r *http.Request) {
	pageStr := r.URL.Query().Get("page")
	limitStr := r.URL.Query().Get("limit")

	page := 1
	limit := 10

	if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
		page = p
	}
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	offset := (page - 1) * limit

	scans, err := db.GetRecentSecurityScans(r.Context(), limit, offset)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve security scans"})
		return
	}
	respondJSON(w, http.StatusOK, scans)
}

func handleGetAlertTriangulation(w http.ResponseWriter, r *http.Request) {
	alertIDStr := chi.URLParam(r, "id")
	alertID, err := uuid.Parse(alertIDStr)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid alert ID format"})
		return
	}

	triangulated, err := db.GetTriangulatedAssets(r.Context(), alertID)
	if err != nil {
		log.Printf("Triangulation error: %v", err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to triangulate response teams"})
		return
	}

	respondJSON(w, http.StatusOK, triangulated)
}

func handleGetSectorReport(w http.ResponseWriter, r *http.Request) {
	userClearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)
	if userClearance == "" {
		userClearance = "UNCLASSIFIED"
	}
	alerts, err := db.GetRecentAlerts(r.Context(), 100, userClearance)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to gather alert data"})
		return
	}

	report := models.SectorReport{
		SectorID:  "NATIONAL_OPERATIONS_CENTER",
		Timestamp: time.Now(),
	}

	// Try to get dynamic agency info if from a specific agency personnel
	tokenUserID, _ := r.Context().Value(middleware.UserIDKey).(string)
	if tokenUserID != "" {
		userID, _ := uuid.Parse(tokenUserID)
		if agency, err := db.GetUserAgencyInfo(r.Context(), userID); err == nil && agency != nil {
			report.SectorID = agency.Name
			if agency.Acronym != nil {
				report.SectorID = fmt.Sprintf("%s (%s)", agency.Name, *agency.Acronym)
			}
		}
	}

	for _, a := range alerts {
		report.TotalAlerts++
		if a.SeverityScore != nil && *a.SeverityScore > 0.8 {
			report.CriticalThreats++
		} else if a.SeverityScore != nil && *a.SeverityScore > 0.4 {
			report.RoutineAlerts++
		}

		if a.SeverityScore != nil {
			report.TrustScoreAvg += float64(a.VerificationCount)
		}
		report.LastIncidentType = a.AlertType
	}

	if report.TotalAlerts > 0 {
		report.TrustScoreAvg /= float64(report.TotalAlerts)
		report.SystemIntegrity = 100.0 - (float64(report.CriticalThreats) / float64(report.TotalAlerts) * 20.0)
	} else {
		report.SystemIntegrity = 100.0
	}

	if report.CriticalThreats > 2 {
		report.ThreatLevel = "CRITICAL"
	} else if report.CriticalThreats > 0 {
		report.ThreatLevel = "HIGH"
	} else if report.TotalAlerts > 5 {
		report.ThreatLevel = "MEDIUM"
	} else {
		report.ThreatLevel = "LOW"
	}

	respondJSON(w, http.StatusOK, report)
}

// authenticateUser remains as a helper
func authenticateUser(ctx context.Context, phoneNumber, password string) (*models.User, error) {
	if !strings.HasPrefix(phoneNumber, "+") {
		phoneNumber = "+" + phoneNumber
	}
	user, err := db.GetUserByPhoneNumber(ctx, phoneNumber)
	if err != nil {
		return nil, err
	}
	if user.Status != "ACTIVE" || user.PasswordHash == nil {
		return nil, bcrypt.ErrMismatchedHashAndPassword
	}
	if err := bcrypt.CompareHashAndPassword([]byte(*user.PasswordHash), []byte(password)); err != nil {
		return nil, err
	}
	// The seeded default password is public: such an account must be given
	// a real password first (nsp-admin set-password), except in local
	// development with the demo accounts.
	if security.IsDefaultPassword(*user.PasswordHash) && !security.DefaultPasswordsAllowed() {
		return nil, security.ErrDefaultPassword
	}
	return user, nil
}

// loginRefused answers a failed sign-in; an account on the public default
// password is told how to get a real one (only someone who typed that
// password can reach this).
func loginRefused(w http.ResponseWriter, err error) {
	if errors.Is(err, security.ErrDefaultPassword) {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "This account still has the default password. Ask an administrator to set a new one."})
		return
	}
	respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Invalid credentials"})
}

func respondJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func handleVerifyAlert(w http.ResponseWriter, r *http.Request) {
	alertIDStr := chi.URLParam(r, "id")
	alertID, err := uuid.Parse(alertIDStr)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid alert ID format"})
		return
	}

	if err := db.VerifyAlert(r.Context(), alertID); err != nil {
		log.Printf("Verify alert error: %v", err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to verify alert"})
		return
	}

	notify(func(ctx context.Context) { notifier.AlertVerified(ctx, alertID) })
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Alert integrity verified"})
}

// handleVerifyID confirms the signed-in user's national ID number with the
// register, through the deployment's verification service
// (identity.VerifierFromEnv). The number must be in the country's format;
// the name and phone sent for matching are the ones on the account, not
// whatever the request says. Without a service (production with no
// NSP_ID_VERIFY_URL) nobody is verified.
func handleVerifyID(w http.ResponseWriter, r *http.Request, sms service.SMSService) {
	var req VerifyNINRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	scheme := identity.For(deploymentCountry.ISO2)
	if scheme == nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "This deployment has no national ID check"})
		return
	}
	number, err := scheme.Validate(req.NIN)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: err.Error()})
		return
	}
	verifier, err := identity.VerifierFromEnv(scheme)
	if err != nil {
		respondJSON(w, http.StatusServiceUnavailable, Response{Success: false, Message: "ID verification is not available on this deployment yet"})
		return
	}

	tokenUserID, _ := r.Context().Value(middleware.UserIDKey).(string)
	userID, err := uuid.Parse(tokenUserID)
	if err != nil {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Unauthorized"})
		return
	}
	user, err := db.GetUserByID(r.Context(), userID)
	if err != nil {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Unauthorized"})
		return
	}
	fullName := ""
	if user.FullName != nil {
		fullName = *user.FullName
	}
	result, err := verifier.Verify(r.Context(), identity.Request{
		Country: scheme.Country, Scheme: scheme.Code, IDNumber: number,
		FullName: fullName, PhoneNumber: user.PhoneNumber,
	})
	if err != nil {
		log.Printf("identity verification failed for %s: %v", userID, err)
		respondJSON(w, http.StatusBadGateway, Response{Success: false, Message: "The ID register could not be reached; try again later"})
		return
	}

	status := "REJECTED"
	if result.Matched {
		status = "VERIFIED"
	}
	db.CreateIdentityVerificationLog(r.Context(), &models.IdentityVerificationLog{
		ID:                 uuid.New(),
		UserID:             userID,
		ProviderReference:  result.Reference,
		VerificationStatus: status,
	})
	if !result.Matched {
		respondJSON(w, http.StatusUnprocessableEntity, Response{Success: false,
			Message: fmt.Sprintf("%s not confirmed: the register has no matching record for your name", scheme.Code)})
		return
	}
	if err := db.SetVerifiedIdentity(r.Context(), userID, number, verifier.Name(), result.Reference); err != nil {
		if errors.Is(err, db.ErrIdentityTaken) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: err.Error()})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update identity status"})
		return
	}
	if sms != nil {
		go func() {
			msg := fmt.Sprintf("Your %s has been verified. Your account's trust level has been raised.", scheme.Code)
			if err := sms.SendSMS(context.Background(), user.PhoneNumber, msg); err != nil {
				log.Printf("⚠️ Failed to send verification confirmation SMS: %v", err)
			}
		}()
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Identity verified with " + verifier.Name()})
}

func handleUpdateDeviceToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Platform string `json:"platform"`
		// Web Push keys, for a UnifiedPush endpoint (the token is its URL).
		Keys struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	userIDStr, _ := r.Context().Value(middleware.UserIDKey).(string)
	userID, _ := uuid.Parse(userIDStr)

	var err error
	if push.IsEndpoint(strings.TrimSpace(req.Token)) {
		if pushRouter == nil || pushRouter.Web == nil {
			respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "This deployment does not send through UnifiedPush"})
			return
		}
		sub := push.Subscription{Endpoint: req.Token, P256DH: req.Keys.P256DH, Auth: req.Keys.Auth}
		err = push.RegisterWebPush(r.Context(), db.Pool, userID, sub, pushRouter.Web.Hosts, req.Platform)
	} else {
		err = push.Register(r.Context(), db.Pool, userID, req.Token, req.Platform)
	}
	switch {
	case errors.Is(err, push.ErrHostNotAllowed):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "This deployment does not send to that push server"})
		return
	case errors.Is(err, push.ErrBadToken), errors.Is(err, push.ErrBadSubscription):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid token"})
		return
	case err != nil:
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update token"})
		return
	}
	if !push.IsEndpoint(req.Token) {
		// Kept for the device record of onboarded phones.
		_ = db.UpdateDeviceFCMToken(r.Context(), userID, req.Token)
	}

	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Device token updated"})
}

func handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	userIDStr, _ := r.Context().Value(middleware.UserIDKey).(string)
	userID, _ := uuid.Parse(userIDStr)
	if err := db.UpdateUserLocation(r.Context(), userID, req.Latitude, req.Longitude); err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update location"})
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Location updated"})
}

func handleGetAllUsers(w http.ResponseWriter, r *http.Request) {
	users, err := db.GetAllUsers(r.Context())
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve users"})
		return
	}
	respondJSON(w, http.StatusOK, users)
}

func handleGetAuditLogs(w http.ResponseWriter, r *http.Request) {
	pageStr := r.URL.Query().Get("page")
	limitStr := r.URL.Query().Get("limit")

	page := 1
	limit := 20

	if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
		page = p
	}
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}

	offset := (page - 1) * limit

	logs, err := db.GetAuditLogs(r.Context(), limit, offset)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve audit logs"})
		return
	}
	respondJSON(w, http.StatusOK, logs)
}
