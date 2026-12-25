#!/usr/bin/env bash
# Make the certificates for sagittarius-buildkit. Run it in the deployed
# forge folder on sagittarius-a:
#
#   buildkit-certs.sh          writes configs/buildkit/{server,client}/
#
# server/ is mounted in the container. client/ goes to the Forge as the
# secrets BUILDKIT_CA (ca.pem), BUILDKIT_CERT (cert.pem) and BUILDKIT_KEY
# (key.pem). The CA key is not kept: to replace a certificate, run the script
# again and set the secrets again.
set -euo pipefail
umask 077

out=configs/buildkit
if [ -e "$out" ]; then
  echo "$out exists. Move it away to make new certificates." >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out/server" "$out/client"

new_key=(-newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes)
openssl req -x509 "${new_key[@]}" -days 3650 -subj "/CN=sagittarius-buildkit CA" \
  -keyout "$work/ca-key.pem" -out "$work/ca.pem"

# sign <name> <key file> <certificate file> <extensions>
sign() {
  openssl req "${new_key[@]}" -subj "/CN=$1" -keyout "$2" -out "$work/$1.csr"
  openssl x509 -req -in "$work/$1.csr" -days 3650 -out "$3" \
    -CA "$work/ca.pem" -CAkey "$work/ca-key.pem" -CAcreateserial \
    -extfile <(printf '%s\n' "$4")
}

sign sagittarius-buildkit "$out/server/server-key.pem" "$out/server/server-cert.pem" \
  $'subjectAltName=IP:10.250.0.20\nextendedKeyUsage=serverAuth'
sign forge-release "$out/client/key.pem" "$out/client/cert.pem" \
  'extendedKeyUsage=clientAuth'
cp "$work/ca.pem" "$out/server/ca.pem"
cp "$work/ca.pem" "$out/client/ca.pem"
