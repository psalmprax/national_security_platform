package security

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestTheDefaultPasswordIsRecognised(t *testing.T) {
	if bcrypt.CompareHashAndPassword([]byte(defaultPasswordHash), []byte("password")) != nil {
		t.Fatal("the default hash is not the public default password")
	}
	if !IsDefaultPassword(defaultPasswordHash) {
		t.Fatal("not recognised")
	}
	own, _ := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.MinCost)
	if IsDefaultPassword(string(own)) {
		t.Fatal("a freshly set password was taken for the seeded default")
	}
	t.Setenv("NSP_ALLOW_DEFAULT_PASSWORD", "")
	if DefaultPasswordsAllowed() {
		t.Fatal("allowed by default")
	}
	t.Setenv("NSP_ALLOW_DEFAULT_PASSWORD", "true")
	if !DefaultPasswordsAllowed() {
		t.Fatal("dev switch ignored")
	}
	t.Setenv("ENV", "production")
	if DefaultPasswordsAllowed() {
		t.Fatal("production must reject the public demo password even when the override is true")
	}
}
