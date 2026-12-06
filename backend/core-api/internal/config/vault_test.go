package config

import "testing"

func TestProductionRequiresVaultAddress(t *testing.T) {
  t.Setenv("ENV", "production")
  t.Setenv("NODE_ENV", "")
  t.Setenv("VAULT_ADDR", "")
  if err := InitVault(); err == nil { t.Fatal("production must fail when Vault address is missing") }
}
