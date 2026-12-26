#!/usr/bin/env bash
# Run inside a network-isolated test container with qemu-user and the release mounted read-only.
set -euo pipefail
release=${1:-/release}
dir=$(mktemp -d)
pid=
finish() {
  if [[ -n $pid ]]; then kill "$pid" || true; wait "$pid" || true; fi
  rm -rf -- "$dir"
}
trap finish EXIT
for arch in armv6 armv7 arm64; do
  case "$arch" in
    armv6) emulator=(qemu-arm -cpu arm1176) ;;
    armv7) emulator=(qemu-arm -cpu cortex-a7) ;;
    arm64) emulator=(qemu-aarch64 -cpu cortex-a53) ;;
  esac
  binary="$release/maxpanel-linux-$arch"
  echo "$arch"
  GOMAXPROCS=1 "${emulator[@]}" "$binary" --init-tls "$dir/tls"
  GOMAXPROCS=1 "${emulator[@]}" "$binary" --hosting --data-dir "$dir/$arch" --listen 127.0.0.1:9443 --tls-cert "$dir/tls/cert.pem" --tls-key "$dir/tls/key.pem" &
  pid=$!
  for _ in {1..30}; do
    if "$release/maxpanel-linux-amd64" --check --listen 127.0.0.1:9443 --tls-cert "$dir/tls/cert.pem" 2>/dev/null; then break; fi
    sleep .2
  done
  "$release/maxpanel-linux-amd64" --check --listen 127.0.0.1:9443 --tls-cert "$dir/tls/cert.pem"
  curl -fsS --cacert "$dir/tls/cert.pem" https://127.0.0.1:9443/ | grep -E 'Create account|MaxPanel' >/dev/null
  test -s "$dir/$arch/state.json"
  python3 /tests/arm-hosting.py "$dir/$arch" "$dir/tls/cert.pem" "${emulator[@]}" "$binary"
  kill "$pid"
  wait "$pid"
  pid=
  echo "PASS $arch HTTPS, administrator setup, hosting catalog and validation"
done
