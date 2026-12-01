package sse

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"national_security_platform/backend/core-api/internal/middleware"
)

const redactedText = "[REDACTED - INSUFFICIENT CLEARANCE]"
const nilUUID = "00000000-0000-0000-0000-000000000000"

// client is one connected SSE subscriber and its current clearance rank.
// The rank is re-checked while the stream is open (see HandleEvents).
type client struct {
	ch        chan string
	clearance atomic.Int32
}

// event is a single alert prepared for delivery: the full payload for
// subscribers cleared for it, and a redacted payload for everyone else.
type event struct {
	full     string
	redacted string
	level    int
}

// Broadcaster handles the SSE client connections logic
type Broadcaster struct {
	clients    map[*client]bool
	newClients chan *client
	defClients chan *client
	messages   chan event
	mutex      sync.RWMutex
}

// Stream is the global broadcaster instance
var Stream *Broadcaster

// Init initializes the SSE stream
func Init() {
	Stream = &Broadcaster{
		clients:    make(map[*client]bool),
		newClients: make(chan *client),
		defClients: make(chan *client),
		messages:   make(chan event),
	}
	go Stream.start()
}

func (b *Broadcaster) start() {
	for {
		select {
		case c := <-b.newClients:
			b.mutex.Lock()
			b.clients[c] = true
			b.mutex.Unlock()

		case c := <-b.defClients:
			b.mutex.Lock()
			if _, ok := b.clients[c]; ok {
				delete(b.clients, c)
				close(c.ch)
			}
			b.mutex.Unlock()

		case ev := <-b.messages:
			b.mutex.RLock()
			for c := range b.clients {
				msg := ev.redacted
				if int(c.clearance.Load()) >= ev.level {
					msg = ev.full
				}
				// Non-blocking send so one slow client cannot block everyone.
				select {
				case c.ch <- msg:
				default:
				}
			}
			b.mutex.RUnlock()
		}
	}
}

// streamPermission is the permission the stream route requires; it is
// re-checked while a connection stays open.
const streamPermission = "alerts.read"

// KeepAlive is how often a quiet stream gets a comment line.
var KeepAlive = 20 * time.Second

func rankOf(level string) int32 {
	if r := middleware.ClearanceRank(level); r > 0 {
		return int32(r)
	}
	return 1 // Unknown clearance is treated as the lowest level (matches GetRecentAlerts)
}

// HandleEvents is the HTTP handler for SSE. It must be mounted behind
// AuthMiddleware and the alerts.read permission. It filters every event
// against the caller's clearance, and re-checks the caller's account every
// SessionCacheTTL: a changed clearance applies to the open stream, and a
// suspended account or a role that lost alerts.read ends it.
func (b *Broadcaster) HandleEvents(w http.ResponseWriter, r *http.Request) {
	clearanceLevel, _ := r.Context().Value(middleware.UserClearanceKey).(string)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// The server's write timeout is for ordinary requests; a stream stays
	// open for as long as the client listens.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
		log.Printf("SSE: the stream may be cut by the server's write timeout: %v", err)
	}
	// Open the stream at once (headers and a comment line), so the browser's
	// EventSource, and anything waiting for the response, is connected
	// before the first event.
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}

	c := &client{ch: make(chan string, 10)}
	c.clearance.Store(rankOf(clearanceLevel))
	b.newClients <- c

	notify := r.Context().Done()
	go func() {
		<-notify
		b.defClients <- c
	}()

	recheck := time.NewTicker(middleware.SessionCacheTTL)
	defer recheck.Stop()
	// A comment now and then keeps proxies from closing a quiet stream.
	keepAlive := time.NewTicker(KeepAlive)
	defer keepAlive.Stop()

	for {
		var msg string
		select {
		case <-keepAlive.C:
			msg = ""
		case <-recheck.C:
			level, ok := middleware.StillAuthorised(r.Context(), streamPermission)
			if !ok {
				return
			}
			c.clearance.Store(rankOf(level))
			continue
		case m, open := <-c.ch:
			if !open {
				return
			}
			msg = m
		}
		var err error
		if msg == "" {
			_, err = fmt.Fprint(w, ": keep-alive\n\n")
		} else {
			_, err = fmt.Fprintf(w, "data: %s\n\n", msg)
		}
		if err != nil {
			break
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}

// BroadcastAlert prepares a raw alert JSON payload (as published on NATS) and
// sends it to subscribers. Subscribers whose clearance is below the alert's
// classification receive a copy with the content and reporter identity
// redacted, mirroring the ABAC rules of GET /api/v1/alerts. Payloads that are
// not valid alert JSON are dropped rather than forwarded.
func BroadcastAlert(raw []byte) {
	if Stream == nil {
		return
	}

	var alert map[string]interface{}
	if err := json.Unmarshal(raw, &alert); err != nil {
		log.Printf("SSE: dropping non-JSON alert payload: %v", err)
		return
	}

	level := 1
	if cl, ok := alert["classification_level"].(string); ok {
		if r := middleware.ClearanceRank(cl); r > 0 {
			level = r
		}
	}

	full, err := json.Marshal(alert)
	if err != nil {
		return
	}

	alert["content_text"] = redactedText
	alert["user_id"] = nilUUID
	delete(alert, "content_media_url")
	delete(alert, "risk_keywords")
	redacted, err := json.Marshal(alert)
	if err != nil {
		return
	}

	Stream.messages <- event{full: string(full), redacted: string(redacted), level: level}
}
