package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"national_security_platform/backend/core-api/internal/brokerauth"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/inbox"
	"national_security_platform/backend/core-api/internal/mq"
	"national_security_platform/backend/core-api/internal/push"
	"national_security_platform/backend/core-api/internal/warnings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var notifier *inbox.Notifier

func startInbox() {
	notifier = &inbox.Notifier{Pool: db.Pool, Tenant: tenant(), Publish: func(subject string, data []byte) error {
		if mq.NC == nil {
			return errors.New("NATS unavailable")
		}
		return mq.NC.Publish(subject, data)
	}}
	// Push notifications wake phones whose app is closed: through Firebase,
	// or a UnifiedPush server of the deployment's choosing (no Google, no
	// internet needed), or both.
	router, err := push.RouterFromEnv(db.Pool)
	switch {
	case err != nil:
		log.Printf("⚠️ Push notifications off: %v", err)
	case router == nil:
		log.Printf("ℹ️ Push notifications off (no FCM service account, no NSP_UNIFIEDPUSH_HOSTS); apps receive messages while open")
	default:
		pushRouter = router
		p := &push.Notifier{Pool: db.Pool, Sender: router}
		notifier.Push = p.Notify
		log.Printf("🔔 Push notifications on (%s)", router.Describe())
	}
}

// pushRouter sends phone notifications (nil when push is off).
var pushRouter *push.Router

// GET /api/v1/push/config — how this deployment sends push notifications,
// so the app registers with the right service (and gives a UnifiedPush
// server the VAPID key when there is one).
func handlePushConfig(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, pushRouter.Config())
}

// PUT /api/v1/me/language {"language":"fr"} — language of the caller's messages.
func handleSetLanguage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Language string `json:"language"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || !inbox.SupportedLanguage(req.Language) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Supported languages: " + strings.Join(inbox.Languages(), ", ")})
		return
	}
	lang := strings.ToLower(req.Language)[:2]
	if _, err := db.Pool.Exec(r.Context(), `UPDATE users SET preferred_language = $2, updated_at = now() WHERE id = $1`, callerID(r), lang); err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to save language"})
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true})
}

// DELETE /api/v1/auth/device-token {"token":"…"} — stop push to this phone
// (sign-out, or the app entering duress mode).
func handleRemoveDeviceToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil || req.Token == "" {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	if err := push.Unregister(r.Context(), db.Pool, callerID(r), req.Token); err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to remove token"})
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true})
}

// notify runs an inbox fan-out after the response is written.
func notify(fn func(ctx context.Context)) {
	if notifier == nil {
		return
	}
	go fn(context.Background())
}

// GET /api/v1/inbox?limit=50&unread=1 — the caller's own messages.
func handleListInbox(w http.ResponseWriter, r *http.Request) {
	id := callerID(r)
	if id == uuid.Nil || notifier == nil {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Sign in to see your messages"})
		return
	}
	msgs, err := notifier.List(r.Context(), id, queryLimit(r, 50, 200), r.URL.Query().Get("unread") == "1")
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to load messages"})
		return
	}
	respondJSON(w, http.StatusOK, msgs)
}

// POST /api/v1/inbox/{id}/read
func handleReadInbox(w http.ResponseWriter, r *http.Request) {
	msgID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || notifier == nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid message ID"})
		return
	}
	switch err := notifier.MarkRead(r.Context(), callerID(r), msgID); {
	case errors.Is(err, inbox.ErrNotFound):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Message not found"})
	case err != nil:
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update message"})
	default:
		respondJSON(w, http.StatusOK, Response{Success: true})
	}
}

// GET /api/v1/inbox/live — how the app opens its live link. The app signs
// in to the broker with this username and its own session token.
func handleInboxLive(w http.ResponseWriter, r *http.Request) {
	id := callerID(r)
	if id == uuid.Nil || notifier == nil {
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Sign in first"})
		return
	}
	port, err := strconv.Atoi(os.Getenv("MQTT_PUBLIC_PORT"))
	if err != nil || port <= 0 {
		port = 8883
	}
	tls := os.Getenv("MQTT_PUBLIC_TLS") != "false"
	respondJSON(w, http.StatusOK, map[string]any{
		"enabled":  os.Getenv("MQTT_PUBLIC_HOST") != "",
		"host":     os.Getenv("MQTT_PUBLIC_HOST"),
		"port":     port,
		"tls":      tls,
		"username": brokerauth.UserPrefix + id.String(),
		"topic":    inbox.Topic(notifier.Tenant, id),
		// Public warnings for the whole country; the app shows first those
		// for where the phone is.
		"warnings_topic": warnings.Topic(notifier.Tenant),
	})
}
