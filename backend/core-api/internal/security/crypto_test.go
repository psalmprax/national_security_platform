package security

import (
  "strings"
  "testing"
)

func TestMasterKeyValidationAndEncryption(t *testing.T) {
  t.Setenv("MASTER_ENCRYPTION_KEY", "")
  if err := ValidateMasterKey(); err == nil { t.Fatal("missing key must be rejected") }
  if _, err := Encrypt("secret"); err == nil { t.Fatal("encryption must reject a missing key") }

  t.Setenv("MASTER_ENCRYPTION_KEY", "not-base64!")
  if err := ValidateMasterKey(); err == nil { t.Fatal("malformed key must be rejected") }

  t.Setenv("MASTER_ENCRYPTION_KEY", "YWJj")
  if err := ValidateMasterKey(); err == nil { t.Fatal("wrong-sized key must be rejected") }

  t.Setenv("MASTER_ENCRYPTION_KEY", GenerateRandomKey())
  if err := ValidateMasterKey(); err != nil { t.Fatalf("valid key rejected: %v", err) }
  encrypted, err := Encrypt("sensitive evidence")
  if err != nil { t.Fatalf("encrypt: %v", err) }
  decrypted, err := Decrypt(encrypted)
  if err != nil { t.Fatalf("decrypt: %v", err) }
  if decrypted != "sensitive evidence" { t.Fatalf("round trip mismatch: %q", decrypted) }
  if strings.Contains(encrypted, "sensitive evidence") { t.Fatal("ciphertext contains plaintext") }
}
