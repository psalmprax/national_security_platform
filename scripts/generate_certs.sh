#!/usr/bin/env bash
# Prepare and validate the TLS material used by docker-compose.
#
# Development mode creates a private local CA and self-signed gateway
# certificate when no certificate material exists. Production mode never
# generates or replaces certificates: operators must provision complete,
# matching certificate/key sets before deployment.
set -euo pipefail

cd "$(dirname "$0")/.."
mode="${NSP_CERTS_MODE:-development}"
case "$mode" in
    development|production) ;;
    *) echo "NSP_CERTS_MODE must be development or production" >&2; exit 2 ;;
esac

mkdir -p certs gateway/certs cockroach-certs

die() {
    echo "ERROR: $*" >&2
    exit 1
}

fingerprint() {
    openssl x509 -in "$1" -noout -fingerprint -sha256 2>/dev/null \
        | cut -d= -f2 | tr -d : | tr 'A-F' 'a-f'
}

# These fingerprints identify the certificates that were published in the
# repository. Their corresponding private keys are compromised as well.
PUBLISHED="9d38e442ac73baaa1e6788b5934c3ec7b1f4c346277591144d3098ab7e500ef6 768734aafc53cc09c4136d6fa429cbe79c770f4247ab28071662b4ffb7512da5"
published=""
for cert in certs/ca.crt cockroach-certs/ca.crt gateway/certs/server.crt; do
    [[ -s "$cert" ]] || continue
    fp="$(fingerprint "$cert")"
    case " $PUBLISHED " in
        *" $fp "*) published="$published $cert" ;;
    esac
done

if [[ -n "$published" ]]; then
    if [[ "$mode" == "production" ]]; then
        die "published certificate material remains on the production host:$published. Provision newly issued certificates and matching keys; this script will not replace operator material."
    fi
    aside="certs/published-$(date -u +%Y%m%dT%H%M%SZ)"
    echo "Published certificate material detected:$published"
    echo "Moving existing certificate files aside to $aside before development re-issuance."
    mkdir -p "$aside"
    for dir in certs gateway/certs cockroach-certs; do
        mkdir -p "$aside/$dir"
        find "$dir" -maxdepth 1 -type f ! -name .gitignore -exec mv {} "$aside/$dir/" \\;
    done
    chmod -R go-rwx "$aside"
fi

# Returns success only for a complete, parseable, unexpired pair whose public
# keys match. A half-pair is an error, never a reason to create a replacement
# key beside an existing certificate.
check_pair() {
    local cert="$1" key="$2" cert_pub key_pub
    if [[ ! -e "$cert" && ! -e "$key" ]]; then
        return 1
    fi
    [[ -s "$cert" && -s "$key" ]] || die "incomplete certificate/key pair: $cert and $key must both be provisioned"
    openssl x509 -in "$cert" -noout >/dev/null 2>&1 || die "invalid certificate: $cert"
    openssl pkey -in "$key" -noout -check >/dev/null 2>&1 || die "invalid private key: $key"
    openssl x509 -in "$cert" -checkend 0 -noout >/dev/null 2>&1 || die "certificate is expired or expires immediately: $cert"
    cert_pub="$(openssl x509 -in "$cert" -pubkey -noout | openssl pkey -pubin -outform DER 2>/dev/null | sha256sum | awk '{print $1}')"
    key_pub="$(openssl pkey -in "$key" -pubout -outform DER 2>/dev/null | sha256sum | awk '{print $1}')"
    [[ -n "$cert_pub" && "$cert_pub" == "$key_pub" ]] || die "certificate and private key do not match: $cert and $key"
    return 0
}

# 1. Development CA. Production deployments receive signed leaf certificates
#    from the operator's PKI and do not need the CA private key on the host.
if [[ "$mode" == "development" ]]; then
    if ! check_pair certs/ca.crt certs/ca.key; then
        echo "Generating a local development CA..."
        openssl genrsa -out certs/ca.key 2048
        openssl req -x509 -new -nodes -key certs/ca.key -sha256 -days 3650 \
            -out certs/ca.crt -subj "/CN=National Security Platform Development CA"
    fi
fi

# Names used by local development services. Production gateway certificates
# are supplied by the operator and are not replaced here.
cat > certs/server.conf <<'EOF'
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

# 2. Gateway HTTPS pair.
if ! check_pair gateway/certs/server.crt gateway/certs/server.key; then
    [[ "$mode" == "development" ]] || die "production requires operator-provisioned gateway/certs/server.crt and server.key"
    echo "Generating a self-signed development gateway certificate..."
    openssl genrsa -out gateway/certs/server.key 2048
    openssl req -new -key gateway/certs/server.key -out certs/server.csr -config certs/server.conf
    openssl x509 -req -in certs/server.csr -CA certs/ca.crt -CAkey certs/ca.key \
        -CAcreateserial -out gateway/certs/server.crt -days 365 -sha256 \
        -extfile certs/server.conf -extensions req_ext
    cp gateway/certs/server.crt certs/server.crt
fi

# 3. CockroachDB CA certificate and node/root-client pairs. Production needs
#    the CA certificate plus complete signed leaf pairs; it must not receive
#    the CA private key. Development can issue the leaf pairs from its local CA.
if [[ ! -s cockroach-certs/ca.crt ]]; then
    [[ "$mode" == "development" ]] || die "production requires cockroach-certs/ca.crt"
    cp certs/ca.crt cockroach-certs/ca.crt
fi
openssl x509 -in cockroach-certs/ca.crt -noout >/dev/null 2>&1 || die "invalid CockroachDB CA certificate"

node_ready=0
client_ready=0
if check_pair cockroach-certs/node.crt cockroach-certs/node.key; then node_ready=1; fi
if check_pair cockroach-certs/client.root.crt cockroach-certs/client.root.key; then client_ready=1; fi

if [[ "$node_ready" -eq 0 && "$client_ready" -eq 0 ]]; then
    [[ "$mode" == "development" ]] || die "production requires matching CockroachDB node and client.root certificate/key pairs"
    echo "Generating CockroachDB development node and root-client certificates..."
    openssl genrsa -out cockroach-certs/node.key 2048
    openssl req -new -key cockroach-certs/node.key -out cockroach-certs/node.csr -subj "/CN=node"
    openssl x509 -req -in cockroach-certs/node.csr -CA cockroach-certs/ca.crt -CAkey certs/ca.key \
        -CAcreateserial -out cockroach-certs/node.crt -days 365 -sha256 \
        -extfile certs/server.conf -extensions req_ext

    openssl genrsa -out cockroach-certs/client.root.key 2048
    openssl req -new -key cockroach-certs/client.root.key -out cockroach-certs/client.root.csr -subj "/CN=root"
    openssl x509 -req -in cockroach-certs/client.root.csr -CA cockroach-certs/ca.crt -CAkey certs/ca.key \
        -CAcreateserial -out cockroach-certs/client.root.crt -days 365 -sha256
elif [[ "$node_ready" -ne 1 || "$client_ready" -ne 1 ]]; then
    die "CockroachDB certificate set is incomplete; both node and client.root pairs must be present"
fi

openssl verify -CAfile cockroach-certs/ca.crt cockroach-certs/node.crt >/dev/null \
    || die "CockroachDB node certificate is not signed by cockroach-certs/ca.crt"
openssl verify -CAfile cockroach-certs/ca.crt cockroach-certs/client.root.crt >/dev/null \
    || die "CockroachDB client.root certificate is not signed by cockroach-certs/ca.crt"

# CockroachDB refuses private keys with permissions broader than 0600.
find certs gateway/certs cockroach-certs -maxdepth 1 -type f -name '*.key' -exec chmod 0600 {} +

echo "TLS material is complete and certificate/key pairs have been validated (mode: $mode)."
ls -l certs/ gateway/certs/ cockroach-certs/
