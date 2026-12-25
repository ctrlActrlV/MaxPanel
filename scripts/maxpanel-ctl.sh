#!/usr/bin/env bash
set -euo pipefail
umask 077
[[ $EUID == 0 ]] || { echo "Run with sudo or as root." >&2; exit 1; }
bin=/usr/local/bin/maxpanel
config=/etc/maxpanel/maxpanel.conf
setting() { awk -F= -v key="$1" '$1 == key {print $2; exit}' "$config"; }
case "${1:-help}" in
  stop|restart|reset-password|reset-totp|backup|uninstall)
    if [[ -d /var/lib/maxpanel/hosting ]]; then
      exec 8>>/var/lib/maxpanel/hosting/operation.lock
      flock -n 8 || { echo "A website operation is in progress. Retry when it finishes." >&2; exit 1; }
    fi ;;
esac
case "${1:-help}" in
  start|stop|restart) systemctl "$1" maxpanel ;;
  status) systemctl status maxpanel --no-pager ;;
  logs) journalctl -u maxpanel -n "${2:-60}" --no-pager ;;
  setup-token)
    token=$("$bin" --setup-token)
    printf '%s\n' "${token:-Administrator already configured.}"
    ;;
  info)
    "$bin" --version
    printf 'HTTPS %s:%s\nSSH port %s\n' "$(setting MP_BIND)" "$(setting MP_PORT)" "$(setting MP_SSH)"
    "$bin" --init-tls /etc/maxpanel/tls
    ;;
  backup)
    file="$PWD/maxpanel-$(date -u +%Y%m%dT%H%M%SZ).tar.gz"
    paths=(etc/maxpanel var/lib/maxpanel/state.json)
    for d in sites keys; do
      if [[ -d /var/lib/maxpanel/hosting/$d ]]; then paths+=("var/lib/maxpanel/hosting/$d"); fi
    done
    (set -C; tar -C / -czf - "${paths[@]}" > "$file")
    echo "This saves panel metadata. Back up website files and databases in Websites."
    printf 'Private backup %s\n' "$file"
    ;;
  reset-password|reset-totp)
    if [[ "$1" == reset-password ]]; then
      IFS= read -r -s -p "New password (12+ characters) " password
      printf '\n'
      IFS= read -r -s -p "Repeat password " repeat
      printf '\n'
      [[ "$password" == "$repeat" ]] || { echo "Passwords differ." >&2; exit 1; }
    else
      read -r -p "Remove two-factor authentication? Type RESET to proceed. " answer
      [[ $answer == RESET ]] || exit 1
    fi
    if systemctl is-active --quiet maxpanel; then
      systemctl stop maxpanel
      trap 'systemctl start maxpanel' EXIT
    fi
    if [[ "$1" == reset-password ]]; then
      printf '%s\n' "$password" | "$bin" --reset-password-stdin
    else
      "$bin" --reset-totp
    fi
    ;;
  update)
    repo=$(setting MP_REPO)
    [[ $repo =~ ^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$ ]] || { echo "Run the new offline installer to upgrade this installation." >&2; exit 1; }
    stage=$(mktemp -d)
    trap 'rm -rf -- "$stage"' EXIT
    get_asset() {
      curl -q -fsSL --proto '=https' --proto-redir '=https' --max-filesize 262144 --max-time 90 --retry 2 \
        "https://github.com/$repo/releases/latest/download/$1" -o "$stage/$1"
    }
    get_asset SHA256SUMS.txt
    expected=$(awk 'NF==2 && $2=="install.sh" {print $1}' "$stage/SHA256SUMS.txt")
    [[ $expected =~ ^[a-f0-9]{64}$ ]] || { echo "Invalid release manifest." >&2; exit 1; }
    get_asset install.sh
    printf '%s  %s\n' "$expected" "$stage/install.sh" | sha256sum -c --status - || { echo "Installer checksum mismatch." >&2; exit 1; }
    bash "$stage/install.sh"
    ;;
  uninstall)
@UNINSTALL@
    ;;
  *) echo "Usage: sudo maxpanel-ctl status | info | logs [n] | start | stop | restart | setup-token | reset-password | reset-totp | backup | update | uninstall" ;;
esac
