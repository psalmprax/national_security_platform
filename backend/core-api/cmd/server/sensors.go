package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"national_security_platform/backend/core-api/internal/brokerauth"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/mq"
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
// to the live feed (alerts.new) and critical ones to responders by SMS.
func startSensorIngest(ctx context.Context, alerts *service.AlertService) {
	sensorStore = &sensors.PGStore{Pool: db.Pool}
	sensorIngest = sensors.NewIngestor(sensorStore, func(ctx context.Context, a *models.Alert) {
		mq.SafePublish(ctx, "alerts.new", a)
		if alerts != nil {
			alerts.NotifyResponders(a, "")
		}
	})
	// Each sensor and app user signs in to the broker with its own login.
	if svc, err := brokerauth.StartFromEnv(ctx, sensorStore.Sensor); err != nil {
		log.Printf("⚠️ Broker auth callout not started (sensors and apps cannot connect): %v", err)
	} else if svc == nil {
		log.Printf("⚠️ Broker auth callout not configured (NATS_AUTH_URL, NATS_CALLOUT_SEED): sensors and apps cannot connect over MQTT")
	} else {
		brokerAuth = svc
	}
	if mq.JS == nil {
		log.Printf("⚠️ Sensor ingest not started: NATS is unavailable")
		return
	}
	if err := mq.EnsureSensorStream(ctx, sensors.StreamSubjects); err != nil {
		log.Printf("⚠️ Sensor ingest not started: %v", err)
		return
	}
	if _, err := mq.ConsumeSensors(ctx, sensorIngest.Handle); err != nil {
		log.Printf("⚠️ Sensor ingest not started: %v", err)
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
	list, err := sensorStore.List(r.Context(), r.URL.Query().Get("tenant"), queryLimit(r, 200, 1000))
	if err != nil {
		sensorError(w, err, "load sensors")
		return
	}
	resp := map[string]any{"sensors": list, "device_classes": sensors.DeviceClasses}
	if sensorIngest != nil {
		resp["ingest"] = sensorIngest.Stats()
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
