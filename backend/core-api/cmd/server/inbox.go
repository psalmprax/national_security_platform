package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"

	"national_security_platform/backend/core-api/internal/brokerauth"
	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/inbox"
	"national_security_platform/backend/core-api/internal/mq"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var notifier *inbox.Notifier

func startInbox() {
	tenant := os.Getenv("NSP_TENANT")
	if tenant == "" {
		tenant = "ng"
	}
	notifier = &inbox.Notifier{Pool: db.Pool, Tenant: tenant, Publish: func(subject string, data []byte) error {
		if mq.NC == nil {
			return errors.New("NATS unavailable")
		}
		return mq.NC.Publish(subject, data)
	}}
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
	})
}
