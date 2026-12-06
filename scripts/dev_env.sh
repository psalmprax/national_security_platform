#!/usr/bin/env bash
# Writes .env for local development with fresh random secrets, once per
# machine. docker-compose reads .env from the repository root by itself.
#
# Development only: production values come from the secret manager and are
# checked by docker-compose.production.yml and Jenkinsfile.remote.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
env_file="${NSP_DEV_ENV_FILE:-$repo_root/.env}"

if [[ "${ENV:-development}" == "production" ]]; then
  echo "Refusing to write development secrets with ENV=production." >&2
  exit 1
fi
if [[ -e "$env_file" ]]; then
  echo "$env_file already exists; leaving it as it is." >&2
  echo "Delete it first to make new development secrets." >&2
  exit 0
fi
command -v openssl >/dev/null || { echo "openssl is required" >&2; exit 1; }

rand_hex() { openssl rand -hex "$1"; }

umask 077
cat > "$env_file" <<EOF
# Local development only. Made by scripts/dev_env.sh on $(date -u +%Y-%m-%d).
# Never copy these values to a shared, staging or production environment.
ENV=development
JWT_SECRET=$(rand_hex 32)
MASTER_ENCRYPTION_KEY=$(openssl rand -base64 32)
NATS_TOKEN=$(rand_hex 24)
NATS_AUTH_PASSWORD=$(rand_hex 24)
NATS_SYS_PASSWORD=$(rand_hex 24)
MINIO_ROOT_PASSWORD=$(rand_hex 24)
GRAFANA_PASSWORD=$(rand_hex 16)
VAULT_DEV_ROOT_TOKEN=$(rand_hex 16)
ALLOWED_ORIGINS=http://localhost:8085,http://localhost:3000
NEXT_PUBLIC_API_URL=http://localhost:8085/api/v1
NEXT_PUBLIC_BASE_URL=http://localhost:8085
EOF

echo "Wrote $env_file (mode 0600) with new development secrets."
echo "Vault AppRole credentials come later from scripts/setup_vault.sh."
