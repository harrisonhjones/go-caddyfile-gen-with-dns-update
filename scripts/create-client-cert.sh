#!/usr/bin/env bash
# Create a TLS client certificate signed by Caddy's local root CA.
#
# The private key and PKCS#12 bundle are written with mode 0600. Only the
# PKCS#12 bundle needs to be copied to the client device.

set -euo pipefail

usage() {
  cat <<'EOF'
Usage: create-client-cert.sh [hostname]

Create client-<lowercase-hostname>.{key,csr,crt,p12} in OUT_DIR. If hostname is
omitted, the local machine's hostname is used.

Environment variables:
  CA_DIR   Caddy local CA directory (default: /data/caddy/pki/authorities/local)
  OUT_DIR  Output directory (default: ./client-certs)
  CN       Certificate common name (default: 5058cl.hhj.me)
  DAYS     Certificate validity in days (default: 365)
  FORCE    Set to 1 to replace existing client files
  LEAF_DIR Optional: pin the new certificate by copying it to
           LEAF_DIR/client-<hostname>.pem (the host path of mtls-leaf-folder)
EOF
}

if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi
if (( $# > 1 )); then
  usage >&2
  exit 2
fi

if ! command -v openssl >/dev/null 2>&1; then
  echo "error: openssl is required" >&2
  exit 1
fi

host="${1:-$(hostname)}"
host="${host,,}"
if [[ -z "$host" || ! "$host" =~ ^[a-z0-9][a-z0-9.-]*$ ]]; then
  echo "error: invalid hostname: ${1:-<empty>}" >&2
  exit 2
fi

CA_DIR="${CA_DIR:-/data/caddy/pki/authorities/local}"
OUT_DIR="${OUT_DIR:-./client-certs}"
CN="${CN:-5058cl.hhj.me}"
DAYS="${DAYS:-365}"
FORCE="${FORCE:-0}"

if [[ ! "$DAYS" =~ ^[1-9][0-9]*$ ]]; then
  echo "error: DAYS must be a positive integer" >&2
  exit 2
fi
if [[ ! -r "$CA_DIR/root.crt" || ! -r "$CA_DIR/root.key" ]]; then
  echo "error: cannot read Caddy root CA files in $CA_DIR" >&2
  exit 1
fi

mkdir -p "$OUT_DIR"
umask 077

base="client-${host}"
key="$OUT_DIR/$base.key"
csr="$OUT_DIR/$base.csr"
ext="$OUT_DIR/$base-ext.cnf"
crt="$OUT_DIR/$base.crt"
p12="$OUT_DIR/$base.p12"
serial="$OUT_DIR/root.srl"

if [[ "$FORCE" != "1" ]]; then
  for path in "$key" "$crt" "$p12"; do
    if [[ -e "$path" ]]; then
      echo "error: $path already exists; set FORCE=1 to replace it" >&2
      exit 1
    fi
  done
fi

openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$key"
openssl req -new -key "$key" -subj "/CN=$CN" -out "$csr"

cat > "$ext" <<'EOF'
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=clientAuth
EOF

openssl x509 -req \
  -in "$csr" \
  -CA "$CA_DIR/root.crt" \
  -CAkey "$CA_DIR/root.key" \
  -CAserial "$serial" \
  -CAcreateserial \
  -days "$DAYS" \
  -sha256 \
  -extfile "$ext" \
  -out "$crt"

openssl verify -CAfile "$CA_DIR/root.crt" "$crt"
openssl x509 -in "$crt" -noout -subject -issuer -dates

openssl pkcs12 -export \
  -out "$p12" \
  -inkey "$key" \
  -in "$crt" \
  -certfile "$CA_DIR/root.crt"

chmod 600 "$key" "$p12"

printf '\nCreated client certificate files:\n'
printf '  certificate: %s\n' "$crt"
printf '  private key: %s\n' "$key"
printf '  PKCS#12:     %s\n' "$p12"
printf 'Import the PKCS#12 file into the client device certificate store.\n'

if [[ -n "${LEAF_DIR:-}" ]]; then
  # Caddy's leaf folder loader only reads *.pem files.
  pinned="$LEAF_DIR/$base.pem"
  mkdir -p "$LEAF_DIR"
  (umask 022; cp "$crt" "$pinned")
  printf '\nPinned certificate: %s\n' "$pinned"
  printf 'Run "caddy reload --force" so Caddy loads it (a plain reload is skipped when the Caddyfile is unchanged).\n'
fi
