package warnings

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PushSender sends one push notification to a phone (internal/push).
type PushSender interface {
	Send(ctx context.Context, token, title, body string, data map[string]string) error
}

// Deliverer tells phones about warnings: every phone with the app open
// hears every warning for the country on its live link (subject
// nsp.v1.{tenant}.warnings; the app shows first those for where it is),
// and phones of people last seen or registered in the area get a push
// notification, so a closed app still rings.
type Deliverer struct {
	Pool    *pgxpool.Pool
	Tenant  string
	Publish func(subject string, data []byte) error
	Push    PushSender
	// MaxPush caps notifications per warning (NSP_WARNING_PUSH_MAX).
	MaxPush int
	// Now is the clock, for tests.
	Now func() time.Time
}

// Subject is the live-link subject (MQTT topic nsp/v1/{tenant}/warnings).
func Subject(tenant string) string { return fmt.Sprintf("nsp.v1.%s.warnings", tenant) }

// Topic is the MQTT topic phones subscribe to.
func Topic(tenant string) string { return fmt.Sprintf("nsp/v1/%s/warnings", tenant) }

// ExerciseSubject carries exercise and test warnings, which only test
// phones subscribe to.
func ExerciseSubject(tenant string) string { return fmt.Sprintf("nsp.v1.%s.warnings.exercise", tenant) }

func (d *Deliverer) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// Deliver sends a warning, or its withdrawal, and returns how many phones
// were sent a push notification.
func (d *Deliverer) Deliver(ctx context.Context, w *Warning, cancel bool) int {
	kind := "warning"
	if cancel {
		kind = "cancel"
	}
	msg, _ := json.Marshal(PhoneMessage{Kind: kind, Warning: w, SentAt: d.now().UTC().Format(time.RFC3339Nano)})
	subject := Subject(d.Tenant)
	if w.Status != "Actual" {
		subject = ExerciseSubject(d.Tenant)
	}
	if d.Publish != nil {
		if err := d.Publish(subject, msg); err != nil {
			log.Printf("⚠️ Warning %s not published to the live link: %v", w.ID, err)
		}
	}
	if cancel || w.Status != "Actual" || d.Push == nil || d.Pool == nil {
		return 0
	}
	return d.push(ctx, w)
}

// push notifies the phones of people last seen in the area, or registered
// in an area that overlaps it.
func (d *Deliverer) push(ctx context.Context, w *Warning) int {
	max := d.MaxPush
	if max <= 0 {
		max = 20000
	}
	rows, err := d.Pool.Query(ctx, `
		SELECT DISTINCT t.token
		FROM warnings w
		JOIN users u ON u.status = 'ACTIVE'
		JOIN push_tokens t ON t.user_id = u.id
		LEFT JOIN lgas l ON l.id = u.lga_id
		WHERE w.id = $1 AND w.area IS NOT NULL AND (
			(u.last_known_location IS NOT NULL AND ST_Intersects(w.area, u.last_known_location))
			OR (l.area_geom IS NOT NULL AND ST_Intersects(w.area, l.area_geom)))
		LIMIT $2`, w.ID, max)
	if err != nil {
		log.Printf("⚠️ Phones in the area of warning %s: %v", w.ID, err)
		return 0
	}
	var tokens []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			tokens = append(tokens, t)
		}
	}
	rows.Close()
	if len(tokens) == max {
		log.Printf("⚠️ Warning %s: push capped at %d phones (NSP_WARNING_PUSH_MAX)", w.ID, max)
	}
	title := w.Headline
	if title == "" {
		title = w.Event
	}
	body := firstNonEmpty(w.Instruction, w.Description, w.AreaDesc)
	if len(body) > 200 {
		body = body[:197] + "…"
	}
	data := map[string]string{"kind": "warning", "id": w.ID.String(), "severity": w.Severity}

	// A few at a time: fast enough for a district, gentle on the push service.
	var mu sync.Mutex
	sent := 0
	work := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range work {
				if err := d.Push.Send(ctx, t, title, body, data); err == nil {
					mu.Lock()
					sent++
					mu.Unlock()
				}
			}
		}()
	}
	for _, t := range tokens {
		work <- t
	}
	close(work)
	wg.Wait()
	return sent
}

// Language is the deployment's language code for choosing among a CAP
// message's translations.
func Language(setting string) string {
	l := strings.ToLower(strings.TrimSpace(setting))
	if len(l) >= 2 {
		return l[:2]
	}
	return "en"
}
