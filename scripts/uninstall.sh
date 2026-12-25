#!/usr/bin/env bash
set -euo pipefail
[[ $EUID == 0 ]] || { echo "Run as root." >&2; exit 1; }
if [[ ${MAXPANEL_PURGE_DATA:-0} == 1 ]] && compgen -G '/var/lib/maxpanel/hosting/sites/*.json' >/dev/null; then
  echo "Hosted sites still exist. Remove them in Websites before purging, or uninstall without purging." >&2
  exit 1
fi
systemctl disable --now maxpanel
rm -f /etc/systemd/system/maxpanel.service /usr/local/bin/maxpanel /usr/local/bin/maxpanel-ctl
systemctl daemon-reload
if [[ ${MAXPANEL_PURGE_DATA:-0} == 1 ]]; then
  rm -rf -- /etc/maxpanel /var/lib/maxpanel
  echo "MaxPanel, certificates and account data removed."
else
  echo "MaxPanel removed. Settings, TLS and state remain in /etc/maxpanel and /var/lib/maxpanel."
fi
