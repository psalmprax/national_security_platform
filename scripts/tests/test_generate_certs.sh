#!/usr/bin/env bash
set -euo pipefail

root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
mkdir -p "$root/scripts"
cp scripts/generate_certs.sh "$root/scripts/generate_certs.sh"
chmod +x "$root/scripts/generate_certs.sh"

# A clean production host must fail closed until the operator supplies the
# gateway and CockroachDB certificate/key sets. It must not mint substitutes.
if (cd "$root" && NSP_CERTS_MODE=production ./scripts/generate_certs.sh >"$root/output.log" 2>&1); then
    echo "expected production certificate validation to fail without provisioned TLS material" >&2
    exit 1
fi

grep -q "production requires operator-provisioned gateway/certs/server.crt and server.key" "$root/output.log"
if find "$root" -type f -name '*.key' -print -quit | grep -q .; then
    echo "production mode unexpectedly generated a private key" >&2
    exit 1
fi

echo "production certificate bootstrap fails closed as expected"
