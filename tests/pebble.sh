#!/usr/bin/env bash
# Starts a private ACME CA in the disposable multi-version Debian container only.
set -euo pipefail
[[ -f /.dockerenv && -f /tmp/test-maxpanel && ! -d /tmp/mp-pebble ]]
mkdir -m 700 /tmp/mp-pebble
cd /tmp/mp-pebble
openssl req -x509 -newkey rsa:2048 -days 1 -nodes -subj '/CN=localhost' \
  -addext 'subjectAltName=IP:127.0.0.1,DNS:localhost' -keyout key.pem -out ca.pem 2>openssl.log
cat > config.json <<'EOF'
{"pebble":{"listenAddress":"127.0.0.1:14000","managementListenAddress":"127.0.0.1:15000",
"certificate":"ca.pem","privateKey":"key.pem","httpPort":80,"tlsPort":443}}
EOF
echo '127.0.0.1 ssl.example.test www.ssl.example.test new.ssl.example.test' >> /etc/hosts
echo '127.0.0.2 offline.example.test' >> /etc/hosts
PEBBLE_VA_NOSLEEP=1 PEBBLE_WFE_NONCEREJECT=0 PEBBLE_AUTHZREUSE=0 pebble -config config.json >pebble.log 2>&1 </dev/null &
echo $! >pid
for _ in {1..25}; do
  if curl -fsS --cacert ca.pem https://127.0.0.1:15000/roots/0 -o root.pem 2>/dev/null; then break; fi
  sleep 1
done
test -s root.pem
curl -fsS --cacert ca.pem https://127.0.0.1:14000/dir | grep -q newOrder
