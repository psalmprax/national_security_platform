package security

import (
	"errors"
	"os"
	"strings"
)

// defaultPasswordHash is the bcrypt hash early migrations gave every
// account (seeded demo accounts, and any account created without a
// password). Its password is public, in this repository's history.
const defaultPasswordHash = "$2a$10$LFMT3Xz5w7EdAe1/MmNhpuNCbET5kb58aIx27jfXIpss8XS9DKmqW"

// ErrDefaultPassword refuses a sign-in with the public default password.
var ErrDefaultPassword = errors.New("account still has the default password")

// IsDefaultPassword reports whether a stored hash is the public default.
func IsDefaultPassword(hash string) bool {
	return hash == defaultPasswordHash
}

// DefaultPasswordsAllowed is true only where NSP_ALLOW_DEFAULT_PASSWORD is
// set, for local development with the demo accounts. Never in production.
func DefaultPasswordsAllowed() bool {
	// Never permit the public demo password in production, even if an
	// operator accidentally carries the development override into deployment.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("NODE_ENV")), "production") {
		return false
	}
	switch strings.ToLower(os.Getenv("NSP_ALLOW_DEFAULT_PASSWORD")) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}
