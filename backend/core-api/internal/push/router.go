package push

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNoSender means the phone registered with a push service this
// deployment does not send through (a Firebase token without Firebase, or a
// UnifiedPush endpoint without NSP_UNIFIEDPUSH_HOSTS).
var ErrNoSender = errors.New("no sender for this kind of push token")

// IsEndpoint reports whether a stored token is a Web Push endpoint (a URL,
// as UnifiedPush gives) rather than a Firebase registration token.
func IsEndpoint(token string) bool {
	return strings.HasPrefix(token, "https://") || strings.HasPrefix(token, "http://")
}

// Router sends each notification through the service the phone registered
// with: Firebase, or a UnifiedPush server (Web Push), so a deployment can
// run either, or both while phones move from one to the other.
type Router struct {
	FCM *Sender
	Web *WebPush
	// Keys returns a Web Push endpoint's keys (default: from push_tokens).
	Keys func(ctx context.Context, endpoint string) (p256dh, auth string, err error)
	Pool *pgxpool.Pool
}

// RouterFromEnv builds a router from FCM_SERVICE_ACCOUNT_* and
// NSP_UNIFIEDPUSH_HOSTS / NSP_VAPID_*. It returns nil when neither is set.
func RouterFromEnv(pool *pgxpool.Pool) (*Router, error) {
	fcm, err := FromEnv()
	if err != nil {
		return nil, fmt.Errorf("firebase: %w", err)
	}
	web, err := WebPushFromEnv()
	if err != nil {
		return nil, fmt.Errorf("unifiedpush: %w", err)
	}
	if fcm == nil && web == nil {
		return nil, nil
	}
	return &Router{FCM: fcm, Web: web, Pool: pool}, nil
}

// Describe says which services are on, for the startup log.
func (r *Router) Describe() string {
	var on []string
	if r.FCM != nil {
		on = append(on, "Firebase project "+r.FCM.ProjectID)
	}
	if r.Web != nil {
		s := "UnifiedPush"
		if r.Web.VAPID != nil {
			s += " with VAPID"
		}
		on = append(on, s)
	}
	return strings.Join(on, " and ")
}

// Send delivers one notification to one registered phone.
func (r *Router) Send(ctx context.Context, token, title, body string, data map[string]string) error {
	if !IsEndpoint(token) {
		if r.FCM == nil {
			return ErrNoSender
		}
		return r.FCM.Send(ctx, token, title, body, data)
	}
	if r.Web == nil {
		return ErrNoSender
	}
	keys := r.Keys
	if keys == nil {
		keys = r.storedKeys
	}
	p256dh, auth, err := keys(ctx, token)
	if err != nil {
		return err
	}
	return r.Web.SendTo(ctx, Subscription{Endpoint: token, P256DH: p256dh, Auth: auth}, Notification{Title: title, Body: body, Data: data})
}

func (r *Router) storedKeys(ctx context.Context, endpoint string) (string, string, error) {
	if r.Pool == nil {
		return "", "", ErrNoSender
	}
	var p256dh, auth *string
	err := r.Pool.QueryRow(ctx, `SELECT p256dh, auth_secret FROM push_tokens WHERE token = $1`, endpoint).Scan(&p256dh, &auth)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrUnregistered
	}
	if err != nil {
		return "", "", err
	}
	if p256dh == nil || auth == nil {
		// Registered before keys were kept: the phone registers again.
		return "", "", ErrUnregistered
	}
	return *p256dh, *auth, nil
}

// Config is what the app needs to choose how to register (GET /api/v1/push/config).
type Config struct {
	Firebase    bool   `json:"firebase"`
	UnifiedPush bool   `json:"unifiedpush"`
	VAPIDKey    string `json:"vapid_public_key,omitempty"`
}

// Config describes the router to apps; a nil router has nothing on.
func (r *Router) Config() Config {
	if r == nil {
		return Config{}
	}
	return Config{Firebase: r.FCM != nil, UnifiedPush: r.Web != nil, VAPIDKey: r.Web.VAPIDPublicKey()}
}
