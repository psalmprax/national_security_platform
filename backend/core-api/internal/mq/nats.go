package mq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var NC *nats.Conn
var JS jetstream.JetStream

// InitNATS initializes the NATS connection and JetStream context
func InitNATS() error {
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		natsURL = "nats://nats:4222"
	}

	var err error
	NC, err = nats.Connect(natsURL)
	if err != nil {
		return fmt.Errorf("failed to connect to NATS: %w", err)
	}

	JS, err = jetstream.New(NC)
	if err != nil {
		return fmt.Errorf("failed to create JetStream context: %w", err)
	}

	// Create a stream if it doesn't exist
	ctx := context.Background()
	_, err = JS.CreateStream(ctx, jetstream.StreamConfig{
		Name:     "ALERTS",
		Subjects: []string{"alerts.>"},
	})
	if err != nil {
		log.Printf("Stream might already exist: %v", err)
	}

	log.Println("✅ NATS JetStream connection established")
	return nil
}

// EnsureAuditStream creates the audit stream if it doesn't exist
func EnsureAuditStream(ctx context.Context) error {
	if JS == nil {
		return fmt.Errorf("jetstream not initialized")
	}
	_, err := JS.CreateStream(ctx, jetstream.StreamConfig{
		Name:     "AUDIT_LOGS",
		Subjects: []string{"audit.logs"},
		Storage:  jetstream.FileStorage,
	})
	if err != nil {
		// Ignore if it already exists, or log warning
		log.Printf("Audit stream check: %v", err)
	}
	return nil
}

// PublishAlert publishes an alert event to NATS
func PublishAlert(ctx context.Context, subject string, data interface{}) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to marshal alert: %w", err)
	}

	_, err = JS.Publish(ctx, subject, payload)
	if err != nil {
		return fmt.Errorf("failed to publish to NATS: %w", err)
	}

	log.Printf("📢 Event published to NATS: %s", subject)
	return nil
}

// SafePublish attempts to publish to NATS, but falls back to secure logging if connection is lost.
// This prevents the API from returning 500 errors during temporary NATS outages.
func SafePublish(ctx context.Context, subject string, data interface{}) {
	payload, err := json.Marshal(data)
	if err != nil {
		log.Printf("❌ CRITICAL: Failed to marshal alert for SafePublish: %v", err)
		return
	}

	if JS != nil {
		_, err = JS.Publish(ctx, subject, payload)
		if err == nil {
			log.Printf("📢 Event safely published to NATS: %s", subject)
			return
		}
		log.Printf("⚠️ NATS Publish failed, falling back to secure audit log: %v", err)
	} else {
		log.Printf("⚠️ NATS JetStream not initialized, falling back to secure audit log")
	}

	// Fallback: Log the alert payload so it can be recovered from container logs
	log.Printf("💾 FAILOVER_LOG [%s]: %s", subject, string(payload))
}

// PublishAudit publishes an audit entry to the audit stream
func PublishAudit(ctx context.Context, entry interface{}) error {
	payload, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("failed to marshal audit entry: %w", err)
	}

	_, err = JS.Publish(ctx, "audit.logs", payload)
	if err != nil {
		return fmt.Errorf("failed to publish audit log: %w", err)
	}

	return nil
}

// Subscribe subscribes to a subject and invokes the handler
func Subscribe(ctx context.Context, subject string, handler func(msg []byte)) error {
	if NC == nil {
		return fmt.Errorf("nats connection not initialized")
	}

	_, err := NC.Subscribe(subject, func(m *nats.Msg) {
		handler(m.Data)
	})
	if err != nil {
		return fmt.Errorf("failed to subscribe: %w", err)
	}

	log.Printf("👂 Subscribed to NATS: %s", subject)
	return nil
}

// ErrDiscardAudit marks an audit message that can never be stored (it is
// malformed); it is removed from the stream instead of being retried.
var ErrDiscardAudit = errors.New("discard audit message")

// AuditRetryDelay is how long a failed audit message waits before redelivery.
const AuditRetryDelay = 15 * time.Second

// auditDisposition decides what happens to an audit message after handling:
// "ack" once stored, "term" if it can never be stored, otherwise "retry".
func auditDisposition(err error) string {
	switch {
	case err == nil:
		return "ack"
	case errors.Is(err, ErrDiscardAudit):
		return "term"
	default:
		return "retry"
	}
}

// SubscribeAudit subscribes to the audit stream. A message is acknowledged
// only once handler has stored it; if handler fails (for example the
// database is down) the message is redelivered after AuditRetryDelay rather
// than lost.
func SubscribeAudit(ctx context.Context, handler func(msg []byte) error) error {
	if JS == nil {
		return fmt.Errorf("jetstream not initialized")
	}

	consumer, err := JS.CreateOrUpdateConsumer(ctx, "AUDIT_LOGS", jetstream.ConsumerConfig{
		Durable:   "AuditWorker",
		AckPolicy: jetstream.AckExplicitPolicy,
	})
	if err != nil {
		return fmt.Errorf("failed to create consumer: %w", err)
	}

	// Consume messages
	_, err = consumer.Consume(func(msg jetstream.Msg) {
		switch auditDisposition(handler(msg.Data())) {
		case "ack":
			_ = msg.Ack()
		case "term":
			_ = msg.Term()
		default:
			_ = msg.NakWithDelay(AuditRetryDelay)
		}
	})
	if err != nil {
		return fmt.Errorf("failed to start consuming: %w", err)
	}

	log.Println("👂 Audit Worker subscribed to audit.logs")
	return nil
}

// ErrDiscard marks a message that can never be processed; it is removed
// from its stream instead of being redelivered.
var ErrDiscard = errors.New("discard message")

// SensorRetryDelay is how long a sensor message that failed for a transient
// reason (database unavailable) waits before redelivery.
const SensorRetryDelay = 2 * time.Second

// sensorDisposition decides what happens to a sensor message after handling.
func sensorDisposition(err error) string {
	switch {
	case err == nil:
		return "ack"
	case errors.Is(err, ErrDiscard):
		return "term"
	default:
		return "retry"
	}
}

// EnsureSensorStream creates or updates the SENSORS stream, which keeps
// device messages (arriving over MQTT) until core-api has processed them.
func EnsureSensorStream(ctx context.Context, subjects []string) error {
	if JS == nil {
		return fmt.Errorf("jetstream not initialized")
	}
	_, err := JS.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:        "SENSORS",
		Description: "Device events, telemetry and status received over MQTT",
		Subjects:    subjects,
		Retention:   jetstream.WorkQueuePolicy,
		Storage:     jetstream.FileStorage,
		MaxAge:      24 * time.Hour,
		MaxMsgSize:  64 * 1024,
		Discard:     jetstream.DiscardOld,
	})
	if err != nil {
		return fmt.Errorf("sensor stream: %w", err)
	}
	return nil
}

// SensorConsumer is one durable consumer of the SENSORS stream.
type SensorConsumer struct {
	Name    string
	Filters []string
	Workers int // messages handled at once
}

// SensorConsumers keeps events apart from telemetry and status, so a flood
// of routine readings (or a slow database) never delays a panic press or a
// gunshot. Events are handled in parallel: concurrent detections are made
// consistent by the database transaction, not by ordering.
func SensorConsumers(events, routine []string) []SensorConsumer {
	return []SensorConsumer{
		{Name: "SensorEvents", Filters: events, Workers: 16},
		{Name: "SensorRoutine", Filters: routine, Workers: 4},
	}
}

// ConsumeSensors processes the SENSORS stream with handler. Replicas share
// each durable consumer, so a message is handled once. A message is
// acknowledged when handler returns nil, removed when it returns an error
// wrapping ErrDiscard, and redelivered after SensorRetryDelay otherwise.
func ConsumeSensors(ctx context.Context, consumers []SensorConsumer, handler func(ctx context.Context, subject string, data []byte) error) ([]jetstream.ConsumeContext, error) {
	if JS == nil {
		return nil, fmt.Errorf("jetstream not initialized")
	}
	// The first version used one unfiltered consumer; a work-queue stream
	// does not allow it beside filtered ones.
	if err := JS.DeleteConsumer(ctx, "SENSORS", "SensorIngest"); err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
		log.Printf("⚠️ Could not remove the old SensorIngest consumer: %v", err)
	}
	var running []jetstream.ConsumeContext
	for _, sc := range consumers {
		consumer, err := JS.CreateOrUpdateConsumer(ctx, "SENSORS", jetstream.ConsumerConfig{
			Durable:        sc.Name,
			FilterSubjects: sc.Filters,
			AckPolicy:      jetstream.AckExplicitPolicy,
			AckWait:        30 * time.Second,
			MaxDeliver:     20,
			MaxAckPending:  sc.Workers * 50,
		})
		if err != nil {
			stopAll(running)
			return nil, fmt.Errorf("sensor consumer %s: %w", sc.Name, err)
		}
		slots := make(chan struct{}, sc.Workers)
		cc, err := consumer.Consume(func(msg jetstream.Msg) {
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				switch sensorDisposition(handler(hctx, msg.Subject(), msg.Data())) {
				case "ack":
					_ = msg.Ack()
				case "term":
					_ = msg.Term()
				default:
					_ = msg.NakWithDelay(SensorRetryDelay)
				}
			}()
		})
		if err != nil {
			stopAll(running)
			return nil, fmt.Errorf("consume sensors (%s): %w", sc.Name, err)
		}
		running = append(running, cc)
	}
	log.Printf("📡 Sensor ingest consuming the SENSORS stream (%d consumers)", len(running))
	return running, nil
}

func stopAll(ccs []jetstream.ConsumeContext) {
	for _, cc := range ccs {
		cc.Stop()
	}
}

// Close closes the NATS connection
func Close() {
	if NC != nil {
		NC.Close()
	}
}
