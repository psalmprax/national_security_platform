#!/bin/bash
# Makes the certificates a docker-compose deployment needs, on the machine it
# runs on: a root CA, the gateway's HTTPS certificate, and CockroachDB's node
# and root client certificates. Run it once before `docker-compose up`; it
# keeps certificates that already exist.
#
# These files are never committed (each folder has its own .gitignore). An
# earlier version of the repository did commit a set, so those keys are
# public: if this script finds them it moves them aside and makes new ones
# (docs/credentials.md).
set -euo pipefail

cd "$(dirname "$0")/.."
mkdir -p certs gateway/certs cockroach-certs

# SHA-256 fingerprints of the certificates that were published in the
# repository (CA, gateway). Certificates signed by that CA are compromised too.
PUBLISHED="9d38e442ac73baaa1e6788b5934c3ec7b1f4c346277591144d3098ab7e500ef6 768734aafc53cc09c4136d6fa429cbe79c770f4247ab28071662b4ffb7512da5"

fingerprint() {
    openssl x509 -in "$1" -noout -fingerprint -sha256 2>/dev/null | cut -d= -f2 | tr -d : | tr 'A-F' 'a-f'
}

published=""
for f in certs/ca.crt cockroach-certs/ca.crt gateway/certs/server.crt; do
    [ -f "$f" ] || continue
    fp=$(fingerprint "$f")
    case " $PUBLISHED " in *" $fp "*) published="$published $f" ;; esac
done
if [ -n "$published" ]; then
    aside="certs/published-$(date -u +%Y%m%dT%H%M%SZ)"
    echo "⚠️  These certificates were published in the repository and must not be used:$published"
    echo "   Moving certs/, gateway/certs/ and cockroach-certs/ to $aside/ and making new ones."
    mkdir -p "$aside"
    for d in certs gateway/certs cockroach-certs; do
        mkdir -p "$aside/$d"
        find "$d" -maxdepth 1 -type f ! -name .gitignore -exec mv {} "$aside/$d/" \;
    done
    chmod -R go-rwx "$aside"
fi

# 1. Root CA (its key stays in certs/ and is not given to any service)
if [ ! -f certs/ca.key ]; then
    echo "Generating Root CA..."
    openssl genrsa -out certs/ca.key 2048
    openssl req -x509 -new -nodes -key certs/ca.key -sha256 -days 3650 -out certs/ca.crt -subj "/CN=National Security Platform Root CA"
else
    echo "Root CA already exists."
fi

# Names the services reach each other by
cat > certs/server.conf <<EOF
[req]
default_bits = 2048
prompt = no
default_md = sha256
distinguished_name = dn
req_extensions = req_ext

[dn]
CN = localhost

[req_ext]
subjectAltName = @alt_names

[alt_names]
DNS.1 = localhost
DNS.2 = core-api
DNS.3 = security-sentinel
DNS.4 = intelligence-service
DNS.5 = vault
DNS.6 = cockroachdb
DNS.7 = gateway
IP.1 = 127.0.0.1
EOF

# 2. Gateway HTTPS certificate (for production, use one from a public or
#    government CA instead: put it in gateway/certs/server.crt and .key)
if [ ! -f gateway/certs/server.key ]; then
    echo "Generating Server Certificate..."
    openssl genrsa -out gateway/certs/server.key 2048
    openssl req -new -key gateway/certs/server.key -out certs/server.csr -config certs/server.conf
    openssl x509 -req -in certs/server.csr -CA certs/ca.crt -CAkey certs/ca.key -CAcreateserial -out gateway/certs/server.crt -days 365 -sha256 -extfile certs/server.conf -extensions req_ext
    cp gateway/certs/server.crt certs/
    cp gateway/certs/server.key certs/
else
    echo "Server Certificate already exists."
fi

# 3. CockroachDB node and root client certificates (the database needs the
#    CA certificate only, not its key)
if [ ! -f cockroach-certs/node.crt ]; then
    echo "Generating CockroachDB Node Certificate..."
    cp certs/ca.crt cockroach-certs/ca.crt

    openssl genrsa -out cockroach-certs/node.key 2048
    openssl req -new -key cockroach-certs/node.key -out cockroach-certs/node.csr -subj "/CN=node"
    openssl x509 -req -in cockroach-certs/node.csr -CA certs/ca.crt -CAkey certs/ca.key -CAcreateserial -out cockroach-certs/node.crt -days 365 -sha256 -extfile certs/server.conf -extensions req_ext

    openssl genrsa -out cockroach-certs/client.root.key 2048
    openssl req -new -key cockroach-certs/client.root.key -out cockroach-certs/client.root.csr -subj "/CN=root"
    openssl x509 -req -in cockroach-certs/client.root.csr -CA certs/ca.crt -CAkey certs/ca.key -CAcreateserial -out cockroach-certs/client.root.crt -days 365 -sha256
else
    echo "CockroachDB Certificates already exist."
fi

# 4. Strict permissions on private keys (CockroachDB refuses looser ones)
echo "Enforcing strict 0600 permissions on all private keys..."
chmod 0600 certs/*.key gateway/certs/*.key cockroach-certs/*.key 2>/dev/null || true

echo "✅ Certificates ready."
ls -l certs/ gateway/certs/ cockroach-certs/
