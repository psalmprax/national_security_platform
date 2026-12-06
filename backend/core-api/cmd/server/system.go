package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"national_security_platform/backend/core-api/internal/db"
	igrpc "national_security_platform/backend/core-api/internal/grpc"
	"national_security_platform/backend/core-api/internal/netstatus"
	"national_security_platform/backend/core-api/internal/security"
)

// decryptAlertPayload decrypts content_text in an alert published on NATS so
// the live stream can release it to subscribers cleared for it (the stream
// redacts it for everyone else). Payloads that cannot be decoded pass through.
func decryptAlertPayload(msg []byte) []byte {
	var m map[string]interface{}
	if err := json.Unmarshal(msg, &m); err != nil {
		return msg
	}
	if ct, ok := m["content_text"].(string); ok && ct != "" {
		if plain, err := security.Decrypt(ct); err == nil {
			m["content_text"] = plain
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return msg
	}
	return out
}

// handleDeviceHeartbeat records a check-in from the mobile app.
func handleDeviceHeartbeat(w http.ResponseWriter, r *http.Request) {
	var hb db.Heartbeat
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&hb); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid heartbeat"})
		return
	}
	if hb.QueuedAlerts < 0 || hb.QueuedAlerts > 10000 {
		hb.QueuedAlerts = 0
	}
	if hb.BatteryPct != nil && (*hb.BatteryPct < 0 || *hb.BatteryPct > 100) {
		hb.BatteryPct = nil
	}
	trim := func(s string, n int) string {
		if len(s) > n {
			return s[:n]
		}
		return s
	}
	hb.Platform, hb.AppVersion, hb.NetworkType = trim(hb.Platform, 20), trim(hb.AppVersion, 20), trim(hb.NetworkType, 20)
	if err := db.RecordHeartbeat(r.Context(), callerID(r), hb); err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to record heartbeat"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"success": true, "next_in_sec": 300})
}

// handleNetworkStatus reports measured backend reachability and field-device check-ins.
func handleNetworkStatus(w http.ResponseWriter, r *http.Request) {
	nodes := netstatus.Nodes(r.Context())
	online := 0
	for _, n := range nodes {
		if n.Status == "ONLINE" {
			online++
		}
	}
	field, err := db.FieldPresenceSummary(r.Context())
	resp := map[string]interface{}{
		"nodes":        nodes,
		"online_nodes": online,
		"total_nodes":  len(nodes),
		"checked_at":   time.Now(),
		"field":        field,
	}
	if err != nil {
		resp["field_error"] = "Field presence unavailable"
	}
	respondJSON(w, http.StatusOK, resp)
}

// handleUplink reports the measured server uplink.
func handleUplink(w http.ResponseWriter, r *http.Request) {
	u := netstatus.Uplink()
	if u == nil {
		respondJSON(w, http.StatusServiceUnavailable, Response{Success: false, Message: "Uplink collector is not running"})
		return
	}
	respondJSON(w, http.StatusOK, u)
}

// handlePipelineStatus reports the automated analysis pipeline: what the
// intelligence service says about itself, what this API observed calling it,
// and the analysis backlog in the database.
func handlePipelineStatus(w http.ResponseWriter, r *http.Request, intel *igrpc.IntelligenceClient) {
	resp := map[string]interface{}{"checked_at": time.Now()}

	if intel != nil {
		resp["client"] = intel.Stats()
	} else {
		resp["client"] = nil
		resp["client_error"] = "Intelligence client not configured"
	}

	if backlog, err := db.GetAnalysisBacklog(r.Context()); err == nil {
		resp["backlog"] = backlog
	} else {
		resp["backlog_error"] = "Backlog unavailable"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, netstatus.IntelligenceHTTPURL()+"/pipeline-status", nil)
	if res, err := http.DefaultClient.Do(req); err == nil {
		defer res.Body.Close()
		var service map[string]interface{}
		if res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&service) == nil {
			resp["service"] = service
		} else {
			resp["service_error"] = "Intelligence service returned " + res.Status
		}
	} else {
		resp["service_error"] = "Intelligence service unreachable"
	}

	respondJSON(w, http.StatusOK, resp)
}
