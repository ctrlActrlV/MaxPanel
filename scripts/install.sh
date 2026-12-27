#!/usr/bin/env bash
# Generated release copies include the helper, unit and per-architecture hashes.
set -euo pipefail

install_panel() {
  umask 077
  die() { printf 'MaxPanel: %s\n' "$*" >&2; exit 1; }
  [[ $EUID == 0 ]] || die "Run with sudo or as root."
  if ! command -v systemctl >/dev/null || [[ ! -d /run/systemd/system ]]; then die "Boot the server with systemd first."; fi
  exec 9>>/run/maxpanel-install.lock
  flock -n 9 || die "Another installer is running."
  # shellcheck disable=SC1091
  . /etc/os-release
  case "${ID:-}" in debian|ubuntu|raspbian) ;; *) die "Use Debian, Ubuntu or Raspberry Pi OS." ;; esac
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    armv7*|armv8l) arch=armv7 ;;
    armv6*) arch=armv6 ;;
    *) die "No build for $(uname -m)." ;;
  esac

  version='@VERSION@'
  repo='@REPO@'
  source_mode='@SOURCE@'
  case "$arch" in
    amd64) expected='@amd64@' ;;
    arm64) expected='@arm64@' ;;
    armv7) expected='@armv7@' ;;
    armv6) expected='@armv6@' ;;
  esac
  [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || die "Use install.sh from a built release or run make release first."

  bin=/usr/local/bin/maxpanel
  ctl=/usr/local/bin/maxpanel-ctl
  unit=/etc/systemd/system/maxpanel.service
  config=/etc/maxpanel/maxpanel.conf
  tls=/etc/maxpanel/tls
  data=/var/lib/maxpanel
  old_bind=0.0.0.0
  old_port=8443
  old_ssh=22
  setting() { awk -F= -v key="$1" '$1 == key {print $2; exit}' "$config"; }
  if [[ -L $config || -L $unit || -L /etc/maxpanel ]]; then die "Use regular files for the service and settings."; fi
  if [[ -f $config ]]; then
    old_bind=$(setting MP_BIND)
    old_port=$(setting MP_PORT)
    old_ssh=$(setting MP_SSH)
    previous_repo=$(setting MP_REPO)
    if [[ -z $repo ]]; then repo=$previous_repo; fi
    if [[ -n $previous_repo && ${repo,,} != "${previous_repo,,}" ]]; then die "The release publisher differs from the configured repository. Check MP_REPO before changing publishers."; fi
  elif [[ -f $unit ]]; then
    old_listen=$(awk '/^ExecStart=/{for(i=1;i<NF;i++) if($i=="--listen") print $(i+1)}' "$unit")
    [[ "$old_listen" == *:* ]] || die "Back up and review your custom unit before migrating."
    old_bind=${old_listen%:*}
    old_port=${old_listen##*:}
  elif [[ -n ${SSH_CONNECTION:-} ]]; then
    old_ssh=${SSH_CONNECTION##* }
  fi
  bind=${MAXPANEL_BIND:-$old_bind}
  port=${MAXPANEL_PORT:-$old_port}
  sshport=${MAXPANEL_SSH_PORT:-$old_ssh}
  valid_port() { [[ "$1" =~ ^[1-9][0-9]{0,4}$ ]] && (( $1 <= 65535 )); }
  if ! valid_port "$port" || ! valid_port "$sshport" || [[ "$port" == "$sshport" ]]; then die "Specify distinct valid panel and SSH ports."; fi
  [[ "$bind" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "MAXPANEL_BIND must be a local IPv4 address."
  [[ -z $repo || $repo =~ ^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$ ]] || die "Invalid GitHub repository."

  for path in /etc/maxpanel "$tls" "$data" "$data/hosting"; do
    if [[ -e $path || -L $path ]]; then
      [[ -d $path && ! -L $path && $(stat -c %u "$path") == 0 ]] || die "Check directory ownership and links at $path."
      (( (8#$(stat -c %a "$path") & 0022) == 0 )) || die "Remove shared write access at $path."
    fi
  done
  for path in "$bin" "$ctl" "$unit" "$config" "$data/state.json" "$tls/cert.pem" "$tls/key.pem" "$data/hosting/operation.lock"; do
    if [[ -e $path || -L $path ]]; then
      [[ -f $path && ! -L $path && $(stat -c '%u:%h' "$path") == 0:1 ]] || die "Check file ownership and links at $path."
    fi
  done
  [[ -d /usr/local/bin ]] || install -d -m 0755 /usr/local/bin
  stage=$(mktemp -d /usr/local/bin/.maxpanel-XXXXXXXX)
  changed=0
  active=0
  enabled=0
  files=("$bin" "$ctl" "$unit" "$config" "$data/state.json" "$tls/cert.pem" "$tls/key.pem")
  finish_install() {
    rc=$?
    set +e
    if (( changed )); then
      printf 'Installation failed. Restoring the previous files.\n' >&2
      systemctl stop maxpanel 2>/dev/null
      if (( ! enabled )); then systemctl disable maxpanel 2>/dev/null; fi
      for i in "${!files[@]}"; do
        if [[ -f $stage/old-$i ]]; then
          cp -p "$stage/old-$i" "${files[i]}" || { printf 'Restore failed. Keep %s for recovery.\n' "$stage" >&2; exit 1; }
        else
          rm -f -- "${files[i]}"
        fi
      done
      systemctl daemon-reload
      if (( active )); then systemctl start maxpanel; fi
    fi
    rm -rf -- "$stage"
    exit "$rc"
  }
  trap finish_install EXIT
  trap 'exit 1' HUP INT TERM
  name="maxpanel-linux-$arch"
  printf 'MaxPanel %s for %s (%s)\n' "$version" "$PRETTY_NAME" "$arch"
  if [[ "$source_mode" == local ]]; then
    cp -- "$(dirname -- "${BASH_SOURCE[0]}")/$name" "$stage/maxpanel"
  else
    curl -q -fLsS --proto '=https' --proto-redir '=https' --max-filesize 33554432 --retry 2 --max-time 180 \
      "https://github.com/$repo/releases/download/$version/$name" -o "$stage/maxpanel"
  fi
  printf '%s  %s\n' "$expected" "$stage/maxpanel" | sha256sum -c --status - || die "Binary checksum mismatch. Service unchanged."
  chmod 0755 "$stage/maxpanel"
  [[ $("$stage/maxpanel" --version) == "MAX Panel $version" ]] || die "Unexpected binary version."
  if [[ -f $tls/key.pem ]]; then chmod 0600 "$tls/key.pem"; fi
  if [[ -f $data/state.json ]]; then chmod 0600 "$data/state.json"; fi
  if [[ -d $data/hosting ]]; then
    exec 8>>"$data/hosting/operation.lock"
    flock -n 8 || die "A website operation is in progress. Wait for it to complete before upgrading."
  fi
  # Standalone packages can bootstrap before APT is reachable.
  nginx_default=0
  if [[ "$source_mode" == github && ! -f "$unit" ]]; then nginx_default=1; fi
  if [[ "${MAXPANEL_NGINX:-$nginx_default}" == 1 ]] && ! command -v nginx >/dev/null; then
    printf 'Installing Nginx from the system repositories...\n'
    (umask 022; export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
      apt-get update -qq
      apt-get install -y --no-install-recommends nginx ca-certificates)
  fi
  cat > "$stage/unit" <<'UNIT'
@UNIT@
UNIT
  cat > "$stage/ctl" <<'HELPER'
@HELPER@
HELPER
  printf 'MP_BIND=%s\nMP_PORT=%s\nMP_SSH=%s\nMP_REPO=%s\n' "$bind" "$port" "$sshport" "$repo" > "$stage/config"
  install -d -m 0700 /etc/maxpanel "$tls" "$data"
  if systemctl is-active --quiet maxpanel; then active=1; fi
  if systemctl is-enabled --quiet maxpanel 2>/dev/null; then enabled=1; fi
  if (( active )); then systemctl stop maxpanel; fi
  for i in "${!files[@]}"; do
    if [[ -f ${files[i]} ]]; then
      cp -p "${files[i]}" "$stage/old-$i" || { if (( active )); then systemctl start maxpanel; fi; die "Backup failed."; }
    fi
  done
  changed=1
  "$stage/maxpanel" --listen "$bind:$port" --init-tls "$tls"
  install -m 0755 "$stage/maxpanel" "$bin"
  install -m 0755 "$stage/ctl" "$ctl"
  install -m 0644 "$stage/unit" "$unit"
  install -m 0600 "$stage/config" "$config"
  systemctl daemon-reload
  systemctl enable --now maxpanel
  for _ in {1..12}; do
    if systemctl is-active --quiet maxpanel && "$bin" --listen "$bind:$port" --check --tls-cert "$tls/cert.pem" 2>"$stage/check"; then
      changed=0
      address=$bind
      if [[ "$address" == 0.0.0.0 ]]; then
        address=$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if ($i ~ /^[0-9.]+$/) {print $i;exit}}' || true)
      fi
      printf '\nOpen https://%s:%s and verify the certificate fingerprint above.\n' "${address:-127.0.0.1}" "$port"
      printf 'Firewall unchanged. If behind NAT, use the server IP or an SSH tunnel.\n'
      token=$("$bin" --setup-token)
      if [[ -n $token ]]; then
        if [[ -t 1 ]]; then printf 'One-time setup token  %s\n' "$token"; fi
        printf 'Get the unused token with sudo maxpanel-ctl setup-token\n'
      fi
      printf 'Check access with sudo maxpanel-ctl doctor\n'
      return
    fi
    sleep 1
  done
  cat "$stage/check" >&2 || true
  die "HTTPS check failed. Check the bind address, port and journal."
}

install_panel
