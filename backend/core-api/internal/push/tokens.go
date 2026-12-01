package push

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var sendsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "nsp_push_sends_total",
	Help: "Push notifications sent, by result.",
}, []string{"result"})

// Notifier sends "you have a message" notifications to a user's phones.
type Notifier struct {
	Pool   *pgxpool.Pool
	Sender interface {
		Send(ctx context.Context, token, title, body string, data map[string]string) error
	}
}

// ErrBadToken is returned for an empty or oversized token.
var ErrBadToken = errors.New("invalid push token")

// Register remembers a Firebase token for user (moving it from any previous
// user, as happens when someone else signs in on the same phone). Web Push
// endpoints go through RegisterWebPush, with their keys.
func Register(ctx context.Context, pool *pgxpool.Pool, user uuid.UUID, token, platform string) error {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 4096 || IsEndpoint(token) {
		return ErrBadToken
	}
	_, err := pool.Exec(ctx, `
		UPSERT INTO push_tokens (token, user_id, platform, p256dh, auth_secret, updated_at)
		VALUES ($1, $2, NULLIF($3, ''), NULL, NULL, now())`,
		token, user, platform)
	return err
}

// CheckWebPush validates a UnifiedPush registration: an endpoint on a push
// server the deployment sends to, and well-formed keys.
func CheckWebPush(sub Subscription, hosts HostList) error {
	if err := hosts.Allows(sub.Endpoint); err != nil {
		return err
	}
	_, _, err := sub.keys()
	return err
}

// RegisterWebPush remembers a UnifiedPush endpoint and its keys for user.
func RegisterWebPush(ctx context.Context, pool *pgxpool.Pool, user uuid.UUID, sub Subscription, hosts HostList, platform string) error {
	sub.Endpoint = strings.TrimSpace(sub.Endpoint)
	if err := CheckWebPush(sub, hosts); err != nil {
		return err
	}
	_, err := pool.Exec(ctx, `
		UPSERT INTO push_tokens (token, user_id, platform, p256dh, auth_secret, updated_at)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, now())`,
		sub.Endpoint, user, platform, strings.TrimRight(sub.P256DH, "="), strings.TrimRight(sub.Auth, "="))
	return err
}

// Unregister forgets a token (sign-out, or duress mode on the phone).
func Unregister(ctx context.Context, pool *pgxpool.Pool, user uuid.UUID, token string) error {
	_, err := pool.Exec(ctx, `DELETE FROM push_tokens WHERE token = $1 AND user_id = $2`, strings.TrimSpace(token), user)
	return err
}

// Notify tells each of the user's phones that a message is waiting.
func (n *Notifier) Notify(ctx context.Context, user uuid.UUID, title, body string) {
	if n == nil || n.Sender == nil {
		return
	}
	rows, err := n.Pool.Query(ctx, `SELECT token FROM push_tokens WHERE user_id = $1`, user)
	if err != nil {
		log.Printf("⚠️ Push tokens for %s: %v", user, err)
		return
	}
	var tokens []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			tokens = append(tokens, t)
		}
	}
	rows.Close()
	for _, t := range tokens {
		err := n.Sender.Send(ctx, t, title, body, map[string]string{"kind": "inbox"})
		switch {
		case err == nil:
			sendsTotal.WithLabelValues("sent").Inc()
		case errors.Is(err, ErrNoSender):
			// Registered with a service this deployment no longer sends through.
			sendsTotal.WithLabelValues("no_sender").Inc()
		case errors.Is(err, ErrUnregistered):
			sendsTotal.WithLabelValues("unregistered").Inc()
			_, _ = n.Pool.Exec(ctx, `DELETE FROM push_tokens WHERE token = $1`, t)
		default:
			sendsTotal.WithLabelValues("failed").Inc()
			log.Printf("⚠️ Push to a phone of %s failed: %v", user, err)
		}
	}
}
