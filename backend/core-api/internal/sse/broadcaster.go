package sse

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"

	"national_security_platform/backend/core-api/internal/middleware"
)

const redactedText = "[REDACTED - INSUFFICIENT CLEARANCE]"
const nilUUID = "00000000-0000-0000-0000-000000000000"

// client is one connected SSE subscriber and the clearance it authenticated with.
type client struct {
	ch        chan string
	clearance int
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
				if c.clearance >= ev.level {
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

// HandleEvents is the HTTP handler for SSE. It must be mounted behind
// AuthMiddleware and a dashboard-role check; it reads the caller's clearance
// from the request context and filters every event against it.
func (b *Broadcaster) HandleEvents(w http.ResponseWriter, r *http.Request) {
	clearanceLevel, _ := r.Context().Value(middleware.UserClearanceKey).(string)
	rank := middleware.ClearanceRank(clearanceLevel)
	if rank == 0 {
		rank = 1 // Unknown clearance is treated as the lowest level (matches GetRecentAlerts)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	c := &client{ch: make(chan string, 10), clearance: rank}
	b.newClients <- c

	notify := r.Context().Done()
	go func() {
		<-notify
		b.defClients <- c
	}()

	for {
		msg, open := <-c.ch
		if !open {
			break
		}
		_, err := fmt.Fprintf(w, "data: %s\n\n", msg)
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
	redacted, err := json.Marshal(alert)
	if err != nil {
		return
	}

	Stream.messages <- event{full: string(full), redacted: string(redacted), level: level}
}
