package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"national_security_platform/backend/core-api/internal/brokerauth"
	"national_security_platform/backend/core-api/internal/db"
	igrpc "national_security_platform/backend/core-api/internal/grpc"
	"national_security_platform/backend/core-api/internal/inbox"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/security"
	"national_security_platform/backend/core-api/internal/sensors"
	"national_security_platform/backend/core-api/internal/service"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var (
	sensorStore  *sensors.PGStore
	sensorIngest *sensors.Ingestor
	brokerAuth   *brokerauth.Service
)

// startSensorIngest wires the SENSORS stream to the ingestor. New incidents go
// to the live feed (alerts.new), to responders by SMS when critical, to the
// intelligence service for analysis, and to the agencies that respond.
func startSensorIngest(ctx context.Context, alerts *service.AlertService, intel *igrpc.IntelligenceClient) {
	sensorStore = &sensors.PGStore{Pool: db.Pool, EventPool: db.FastPool, Tenant: tenant()}
	sensorIngest = sensors.NewIngestor(sensorStore, func(ctx context.Context, a *models.Alert) {
		mq.SafePublish(ctx, "alerts.new", a)
		if alerts != nil {
			alerts.NotifyResponders(a, "")
		}
		if intel != nil && a.ContentText != nil {
			if text, err := security.Decrypt(*a.ContentText); err == nil {
				go intel.AnalyzeAlert(context.Background(), a.ID.String(), text, "en")
			}
		}
		id := a.ID
		notify(func(ctx context.Context) { notifier.NewIncident(ctx, id) })
	})

	// Each sensor and app user signs in to the broker with its own login.
	if svc, err := brokerauth.StartFromEnv(ctx, mq.NC, sensorStore.Sensor); err != nil {
		if isProductionEnvironment() {
			log.Fatalf("Production broker auth callout failed to start: %v", err)
		}
		log.Printf("⚠️ Broker auth callout not started (sensors and apps cannot connect): %v", err)
	} else if svc == nil {
		if isProductionEnvironment() {
			log.Fatal("Production broker auth callout is not configured; NATS_AUTH_URL and NATS_CALLOUT_SEED are required")
		}
		log.Printf("⚠️ Broker auth callout not configured (NATS_AUTH_URL, NATS_CALLOUT_SEED): sensors and apps cannot connect over MQTT")
	} else {
		brokerAuth = svc
		// A user whose access is withdrawn loses their live link at once.
		middleware.OnSessionChanged = func(userID string) {
			st, err := middleware.SessionLookup(context.Background(), userID)
			if err != nil || st.Status != "ACTIVE" {
				brokerAuth.Kick(mq.NC, brokerauth.UserKey(userID))
			}
		}
	}

	go sensorHousekeeping(ctx)

	if mq.JS == nil {
		log.Printf("⚠️ Sensor ingest not started: NATS is unavailable")
		return
	}
	if err := mq.EnsureSensorStream(ctx, sensors.StreamSubjects); err != nil {
		log.Printf("⚠️ Sensor ingest not started: %v", err)
		return
	}
	if _, err := mq.ConsumeSensors(ctx, mq.SensorConsumers(sensors.EventSubjects, sensors.RoutineSubjects), sensorIngest.Handle); err != nil {
		log.Printf("⚠️ Sensor ingest not started: %v", err)
	}
}

func tenant() string {
	if t := os.Getenv("NSP_TENANT"); t != "" {
		return t
	}
	return "ng"
}

// sensorHousekeeping runs on every replica: it adds this replica's counts to
// the shared totals, reports sensors that went offline, silent or low on
// battery (each once, whichever replica gets there first), and publishes
// the time for sensors that have no clock of their own.
func sensorHousekeeping(ctx context.Context) {
	flush := time.NewTicker(30 * time.Second)
	attention := time.NewTicker(time.Minute)
	clock := time.NewTicker(30 * time.Second)
	defer flush.Stop()
	defer attention.Stop()
	defer clock.Stop()
	timeSubject := fmt.Sprintf("nsp.v1.%s.time", tenant())
	for {
		select {
		case <-ctx.Done():
			return
		case <-flush.C:
			if err := sensorIngest.FlushCounts(ctx, sensorStore.AddCounts); err != nil {
				log.Printf("⚠️ Sensor counts not saved (kept for next time): %v", err)
			}
		case <-attention.C:
			list, err := sensorStore.ClaimAttention(ctx)
			if err != nil {
				log.Printf("⚠️ Sensor attention check: %v", err)
				continue
			}
			var problems []inbox.SensorProblem
			for _, a := range list {
				p := inbox.SensorProblem{SensorID: a.SensorID, Name: a.Name, Reason: a.Reason}
				if a.Battery != nil {
					p.Battery = *a.Battery
				}
				problems = append(problems, p)
			}
			if notifier != nil {
				notifier.SensorProblems(ctx, problems)
			}
		case now := <-clock.C:
			if mq.NC != nil {
				b, _ := json.Marshal(map[string]any{"ts": now.UTC(), "unix": now.Unix()})
				_ = mq.NC.Publish(timeSubject, b)
			}
		}
	}
}

// GET /api/v1/time — for devices without a reliable clock. Connect
// passwords and messages must carry a time within minutes of this.
func handleTime(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	respondJSON(w, http.StatusOK, map[string]any{"ts": now, "unix": now.Unix()})
}

// GET /api/v1/sensors/{id}/events/{eventID}/proof
func handleSensorEventProof(w http.ResponseWriter, r *http.Request) {
	p, err := sensorStore.Prove(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "eventID"))
	switch {
	case errors.Is(err, sensors.ErrUnknownSensor):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Event not found"})
	case errors.Is(err, sensors.ErrNoEnvelope):
		respondJSON(w, http.StatusConflict, Response{Success: false, Message: err.Error()})
	case err != nil:
		sensorError(w, err, "check the event")
	default:
		respondJSON(w, http.StatusOK, p)
	}
}

func sensorError(w http.ResponseWriter, err error, action string) {
	var inv *sensors.InvalidError
	switch {
	case errors.As(err, &inv):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: inv.Msg})
	case errors.Is(err, sensors.ErrSensorExists):
		respondJSON(w, http.StatusConflict, Response{Success: false, Message: err.Error()})
	case errors.Is(err, sensors.ErrUnknownSensor):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Sensor not found"})
	case errors.Is(err, sensors.ErrUnknownGeofence):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Geofence not found"})
	default:
		log.Printf("sensor %s failed: %v", action, err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to " + action})
	}
}

func queryLimit(r *http.Request, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// GET /api/v1/sensors
func handleListSensors(w http.ResponseWriter, r *http.Request) {
	list, err := sensorStore.List(r.Context(), tenant(), queryLimit(r, 200, 1000))
	if err != nil {
		sensorError(w, err, "load sensors")
		return
	}
	resp := map[string]any{"sensors": list, "device_classes": sensors.DeviceClasses, "tenant": tenant()}
	// Totals for the last 24 hours across every replica.
	if sum, err := sensorStore.IngestSummary(r.Context(), time.Now().Add(-24*time.Hour)); err == nil {
		resp["summary"] = sum
	}
	if brokerAuth != nil {
		resp["broker_logins"] = brokerAuth.Stats()
	}
	respondJSON(w, http.StatusOK, resp)
}

// POST /api/v1/sensors — the secret is returned once and never again.
func handleRegisterSensor(w http.ResponseWriter, r *http.Request) {
	var reg sensors.Registration
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&reg); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	s, secret, err := sensorStore.Register(r.Context(), reg, callerID(r))
	if err != nil {
		sensorError(w, err, "register sensor")
		return
	}
	respondJSON(w, http.StatusCreated, map[string]any{
		"sensor": s,
		"secret": secret,
		"mqtt": map[string]string{
			"events":    "nsp/v1/" + s.Tenant + "/sensors/" + s.ID + "/events",
			"telemetry": "nsp/v1/" + s.Tenant + "/sensors/" + s.ID + "/telemetry",
			"status":    "nsp/v1/" + s.Tenant + "/sensors/" + s.ID + "/status",
			"config":    "nsp/v1/" + s.Tenant + "/sensors/" + s.ID + "/config",
		},
		"login": map[string]string{
			"username": s.ID,
			"password": "v1:<unix seconds>:<hex HMAC-SHA256 of \"mqtt-connect:" + s.Tenant + ":" + s.ID + ":<unix seconds>\" under the secret>, computed fresh on each connect",
		},
		"note": "Store the secret on the device now. It is not shown again; rotate it if it is lost.",
	})
}

// PATCH /api/v1/sensors/{id}
func handleUpdateSensor(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var u sensors.Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&u); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	s, err := sensorStore.Apply(r.Context(), id, u, callerID(r))
	if err != nil {
		sensorError(w, err, "update sensor")
		return
	}
	if sensorIngest != nil {
		sensorIngest.Forget(id)
	}
	if u.Threshold != nil || u.Status != nil {
		pushSensorConfig(r.Context(), s.ID)
	}
	if s.Status != sensors.StatusActive && brokerAuth != nil {
		brokerAuth.Kick(mq.NC, brokerauth.SensorKey(s.ID))
	}
	respondJSON(w, http.StatusOK, s)
}

// POST /api/v1/sensors/{id}/rotate-secret
func handleRotateSensorSecret(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	secret, err := sensorStore.RotateSecret(r.Context(), id, callerID(r))
	if err != nil {
		sensorError(w, err, "rotate secret")
		return
	}
	if sensorIngest != nil {
		sensorIngest.Forget(id)
	}
	// The device's current login was made with the old secret.
	if brokerAuth != nil {
		brokerAuth.Kick(mq.NC, brokerauth.SensorKey(id))
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"sensor_id": id,
		"secret":    secret,
		"note":      "The old secret no longer works. Load the new one onto the device.",
	})
}

// GET /api/v1/sensors/{id}/events
func handleSensorEvents(w http.ResponseWriter, r *http.Request) {
	events, err := sensorStore.Events(r.Context(), chi.URLParam(r, "id"), queryLimit(r, 100, 500))
	if err != nil {
		sensorError(w, err, "load sensor events")
		return
	}
	respondJSON(w, http.StatusOK, events)
}

// pushSensorConfig sends the sensor its settings, signed with its own secret
// so the device can tell they came from the platform. Best effort: a device
// that is offline picks up its settings when it next connects and asks.
func pushSensorConfig(ctx context.Context, id string) {
	if mq.NC == nil {
		return
	}
	s, err := sensorStore.Sensor(ctx, id)
	if err != nil {
		log.Printf("sensor config for %s not sent: %v", id, err)
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"v": 1, "eid": uuid.NewString(), "sid": s.ID, "ten": s.Tenant, "ts": time.Now().UTC(), "kind": "config",
		"data": map[string]any{"status": s.Status, "threshold": s.Threshold},
	})
	env, _ := json.Marshal(sensors.Sign(payload, s.Secret))
	if err := mq.NC.Publish(sensors.Subject(s.Tenant, s.ID, sensors.ChannelConfig), env); err != nil {
		log.Printf("sensor config for %s not sent: %v", id, err)
	}
}

// GET /api/v1/geofences
func handleListGeofences(w http.ResponseWriter, r *http.Request) {
	list, err := sensorStore.Geofences(r.Context(), tenant())
	if err != nil {
		sensorError(w, err, "load geofences")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"geofences": list})
}

// POST /api/v1/geofences
func handleCreateGeofence(w http.ResponseWriter, r *http.Request) {
	var in sensors.GeofenceInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	g, err := sensorStore.CreateGeofence(r.Context(), in, callerID(r))
	if err != nil {
		sensorError(w, err, "create geofence")
		return
	}
	respondJSON(w, http.StatusCreated, g)
}

// DELETE /api/v1/geofences/{id}
func handleDeleteGeofence(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Geofence not found"})
		return
	}
	if err := sensorStore.DeleteGeofence(r.Context(), id, callerID(r)); err != nil {
		sensorError(w, err, "delete geofence")
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Geofence removed"})
}


// isProductionEnvironment is shared by the Core API's secondary startup
// components so that required production services fail closed consistently.
func isProductionEnvironment() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("NODE_ENV")), "production")
}
