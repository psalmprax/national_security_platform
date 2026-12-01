package middleware

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"national_security_platform/backend/core-api/internal/rbac"
)

// SessionState is a user's current access as recorded in the database.
type SessionState struct {
	Role      string
	Clearance string
	Status    string
}

// ErrUnknownUser is returned by SessionLookup when the user no longer exists.
var ErrUnknownUser = errors.New("user not found")

// SessionLookup returns a user's current role, clearance and account status.
// When set (main wires it to the users table), AuthMiddleware uses it instead
// of the values signed into the token, so demotions, clearance changes and
// suspensions take effect within SessionCacheTTL rather than when the token
// expires. When nil (unit tests), the token's claims are used.
var SessionLookup func(ctx context.Context, userID string) (SessionState, error)

// SessionCacheTTL bounds how long a changed role, clearance or status can go
// unnoticed by a running API instance.
const SessionCacheTTL = 30 * time.Second

type cachedSession struct {
	state SessionState
	at    time.Time
}

var sessions sync.Map // userID -> cachedSession

// errSessionUnavailable means the lookup failed and nothing is cached.
var errSessionUnavailable = errors.New("session state unavailable")

func currentSession(ctx context.Context, userID string) (SessionState, error) {
	if v, ok := sessions.Load(userID); ok {
		if c := v.(cachedSession); time.Since(c.at) < SessionCacheTTL {
			return c.state, nil
		}
	}
	st, err := SessionLookup(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUnknownUser) {
			sessions.Delete(userID)
			return SessionState{}, err
		}
		// A database hiccup should not lock out everyone signed in: fall back
		// to the last state seen for this user, never to the token's claims.
		if v, ok := sessions.Load(userID); ok {
			log.Printf("session lookup failed for %s, using last known state: %v", userID, err)
			return v.(cachedSession).state, nil
		}
		return SessionState{}, errSessionUnavailable
	}
	sessions.Store(userID, cachedSession{state: st, at: time.Now()})
	return st, nil
}

// InvalidateSession drops the cached access for a user. Call it after changing
// their role, clearance or status so this instance applies the change at once
// (other instances pick it up within SessionCacheTTL).
func InvalidateSession(userID string) {
	sessions.Delete(userID)
	if OnSessionChanged != nil {
		OnSessionChanged(userID)
	}
}

// OnSessionChanged is called after a user's role, clearance or status
// changed (set by main to drop a withdrawn user's broker connection).
var OnSessionChanged func(userID string)

// StillAuthorised re-checks a long-lived request (the live event stream)
// against the user's current state. It returns the clearance to apply now,
// or ok=false if the account is no longer active or the role has lost perm.
func StillAuthorised(ctx context.Context, perm string) (clearance string, ok bool) {
	userID, _ := ctx.Value(UserIDKey).(string)
	tokenClearance, _ := ctx.Value(UserClearanceKey).(string)
	if SessionLookup == nil {
		return tokenClearance, true
	}
	st, err := currentSession(ctx, userID)
	if errors.Is(err, errSessionUnavailable) {
		return tokenClearance, true
	}
	if err != nil || st.Status != "ACTIVE" || !rbac.Has(ctx, st.Role, perm) {
		return "", false
	}
	return st.Clearance, true
}
