#!/usr/bin/env bash
# Development-only Vault bootstrap. Production Vault must be provisioned by
# the service owner using the approved PKI / secret-management runbook.
set -euo pipefail

if [[ "${ENV:-development}" == "production" || "${NODE_ENV:-}" == "production" ]]; then
  echo "Refusing to configure Vault from this development helper in production." >&2
  exit 1
fi

VAULT_ADDR="${VAULT_ADDR:-http://127.0.0.1:8200}"
VAULT_CONTAINER="${VAULT_CONTAINER:-national_security_platform-vault-1}"
VAULT_TOKEN="${VAULT_TOKEN:-}"

case "$VAULT_ADDR" in
  http://127.0.0.1:*|http://localhost:*|http://vault:8200) ;;
  *)
    echo "This helper accepts only a local development Vault endpoint." >&2
    exit 1
    ;;
esac

if [[ -z "$VAULT_TOKEN" ]]; then
  echo "Set VAULT_TOKEN to the local development Vault token; no token is hard-coded." >&2
  exit 1
fi
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 1; }
command -v docker >/dev/null || { echo "docker is required" >&2; exit 1; }

dev_db_password="${DEV_DB_PASSWORD:-$(openssl rand -hex 24)}"
dev_jwt_secret="${DEV_JWT_SECRET:-$(openssl rand -hex 32)}"
dev_nats_token="${DEV_NATS_TOKEN:-$(openssl rand -hex 24)}"
dev_nats_auth_password="${DEV_NATS_AUTH_PASSWORD:-$(openssl rand -hex 24)}"
dev_nats_sys_password="${DEV_NATS_SYS_PASSWORD:-$(openssl rand -hex 24)}"
dev_master_key="${DEV_MASTER_ENCRYPTION_KEY:-$(openssl rand -base64 32)}"
dev_at_api_key="${DEV_AT_API_KEY:-$(openssl rand -hex 24)}"
dev_evidence_private="${DEV_EVIDENCE_SIGNING_PRIVATE_KEY:-$(openssl rand -base64 32 | tr -d '\n')}"
dev_evidence_key_id="${DEV_EVIDENCE_SIGNING_KEY_ID:-dev-evidence-$(date +%Y%m%d)}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
command -v go >/dev/null || { echo "go is required to generate a development NATS callout key" >&2; exit 1; }
callout_pair="$(cd "$repo_root/backend/core-api" && go run ./cmd/nats-callout-key)"
dev_nats_callout_issuer="$(printf "%s\n" "$callout_pair" | sed -n 's/^NATS_CALLOUT_ISSUER=//p')"
dev_nats_callout_seed="$(printf "%s\n" "$callout_pair" | sed -n 's/^NATS_CALLOUT_SEED=//p')"
if [[ -z "$dev_nats_callout_issuer" || -z "$dev_nats_callout_seed" ]]; then
  echo "Could not generate the development NATS account callout key." >&2
  exit 1
fi

vault() {
  docker exec \
    -e VAULT_ADDR="$VAULT_ADDR" \
    -e VAULT_TOKEN="$VAULT_TOKEN" \
    "$VAULT_CONTAINER" vault "$@"
}

echo "Checking local development Vault..."
vault status >/dev/null

echo "Enabling the development KV v2 mount (if needed)..."
vault secrets enable -path=secret kv-v2 >/dev/null 2>&1 || true

echo "Writing randomly generated development-only secrets..."
vault kv put secret/national-security-platform/core-api \
  DB_PASSWORD="$dev_db_password" \
  JWT_SECRET="$dev_jwt_secret" \
  MASTER_ENCRYPTION_KEY="$dev_master_key" \
  NATS_TOKEN="$dev_nats_token" \
  NATS_AUTH_PASSWORD="$dev_nats_auth_password" \
  NATS_SYS_PASSWORD="$dev_nats_sys_password" \
  NATS_CALLOUT_SEED="$dev_nats_callout_seed" \
  AT_API_KEY="$dev_at_api_key" \
  EVIDENCE_SIGNING_PRIVATE_KEY="$dev_evidence_private" \
  EVIDENCE_SIGNING_KEY_ID="$dev_evidence_key_id" >/dev/null

echo "Creating the minimum read-only development policy..."
policy_file=$(mktemp)
trap 'rm -f "$policy_file"' EXIT
cat > "$policy_file" <<'POLICY'
path "secret/data/national-security-platform/core-api" {
  capabilities = ["read"]
}
POLICY
vault policy write core-api-policy "$policy_file" >/dev/null

echo "Enabling AppRole and creating a short-lived development role..."
vault auth enable approle >/dev/null 2>&1 || true
vault write auth/approle/role/core-api \
  token_policies=core-api-policy \
  token_ttl=1h \
  token_max_ttl=4h >/dev/null

role_id=$(vault read -field=role_id auth/approle/role/core-api/role-id)
secret_id=$(vault write -f -field=secret_id auth/approle/role/core-api/secret-id)

# Keep the generated test credentials out of terminal logs. This file is
# ignored by Git and readable only by the current OS user.
umask 077
cat > .vault-dev-approle.env <<EOF
VAULT_ADDR=$VAULT_ADDR
VAULT_ROLE_ID=$role_id
VAULT_SECRET_ID=$secret_id
NATS_TOKEN=$dev_nats_token
NATS_AUTH_PASSWORD=$dev_nats_auth_password
NATS_SYS_PASSWORD=$dev_nats_sys_password
NATS_CALLOUT_ISSUER=$dev_nats_callout_issuer
EOF

echo "Local development Vault bootstrap complete."
echo "AppRole credentials and non-secret development broker settings were written to .vault-dev-approle.env (mode 0600)."
echo "Load it into your shell before starting Compose: set -a; . ./.vault-dev-approle.env; set +a"
echo "Never use these development secrets or this script in production."
