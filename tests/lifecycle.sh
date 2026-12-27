#!/usr/bin/env bash
set -euo pipefail
[[ -f /.dockerenv && -f /release/offline.sh && ! -e /etc/maxpanel && ! -e /var/lib/maxpanel ]] || exit 2
mkdir -p /run/systemd/system /etc/systemd/system
touch /tmp/mp-test-only
install -m 0755 /tests/fixtures/systemctl /usr/local/bin/systemctl
export MAXPANEL_NGINX=0 MAXPANEL_PORT=9443 MAXPANEL_BIND=127.0.0.1 MAXPANEL_SSH_PORT=2222
bash /release/*.run
grep -q '^MP_SSH=2222$' /etc/maxpanel/maxpanel.conf
test "$(stat -c %a /var/lib/maxpanel/state.json)" = 600
test "$(stat -c %a /etc/maxpanel/tls/key.pem)" = 600
token=$(maxpanel-ctl setup-token)
test "${#token}" -ge 20
maxpanel-ctl info
state=$(sha256sum /etc/maxpanel/{tls/*.pem,maxpanel.conf} /var/lib/maxpanel/state.json)
report=$(maxpanel-ctl doctor)
[[ $report == *'Local HTTPS and version verified'* && $report != *"$token"* ]]
[[ $report == *'127.0.0.1:9443:127.0.0.1:9443 -p 2222 user@server'* ]]
[[ $report == *'only accepts local connections'* ]]
[[ $state == "$(sha256sum /etc/maxpanel/{tls/*.pem,maxpanel.conf} /var/lib/maxpanel/state.json)" ]]
cp /etc/maxpanel/maxpanel.conf /tmp/doctor.conf
sed -i 's/^MP_PORT=.*/MP_PORT=bad/' /etc/maxpanel/maxpanel.conf
if maxpanel-ctl doctor; then exit 1; fi
sed -i 's/^MP_PORT=.*/MP_PORT=9444/' /etc/maxpanel/maxpanel.conf
if maxpanel-ctl doctor; then exit 1; fi
cp /tmp/doctor.conf /etc/maxpanel/maxpanel.conf
maxpanel-ctl stop
if maxpanel-ctl doctor; then exit 1; fi
MAXPANEL_BIND=0.0.0.0 bash /release/offline.sh
report=$(maxpanel-ctl doctor)
[[ $report == *'127.0.0.1:9443:127.0.0.1:9443 -p 2222'* && $report == *'provider and host'* ]]
MAXPANEL_BIND=127.0.0.2 bash /release/offline.sh
report=$(maxpanel-ctl doctor)
[[ $report == *'127.0.0.1:9443:127.0.0.2:9443 -p 2222'* ]]
bash /release/offline.sh
echo "PASS access checks, non-default bindings, custom ports, stopped service and invalid settings"
# The panel must stay up if another process owns a website operation.
(
  exec 7>>/var/lib/maxpanel/hosting/operation.lock
  flock -n 7
  if bash /release/offline.sh; then exit 1; fi
  if maxpanel-ctl restart; then exit 1; fi
  if maxpanel-ctl uninstall; then exit 1; fi
  systemctl is-active --quiet maxpanel
)
touch /var/lib/maxpanel/hosting/sites/registered.json
if MAXPANEL_PURGE_DATA=1 maxpanel-ctl uninstall; then exit 1; fi
rm /var/lib/maxpanel/hosting/sites/registered.json
systemctl is-active --quiet maxpanel
cd /tmp
maxpanel-ctl backup
tar -tzf maxpanel-*.tar.gz | grep -qx var/lib/maxpanel/state.json
unset MAXPANEL_BIND MAXPANEL_PORT MAXPANEL_SSH_PORT
before=$(sha256sum /etc/maxpanel/{tls/key.pem,maxpanel.conf} /var/lib/maxpanel/state.json)
bash /release/offline.sh
[[ $(maxpanel-ctl setup-token) == "$token" ]]
if MAXPANEL_PORT=invalid bash /release/offline.sh; then exit 1; fi
cp /release/offline.sh .
printf 'invalid' > maxpanel-linux-amd64
if bash offline.sh; then exit 1; fi
touch /tmp/fail-activation
if MAXPANEL_PORT=9444 bash /release/offline.sh; then exit 1; fi
sleep .3
maxpanel --check --tls-cert /etc/maxpanel/tls/cert.pem --listen 127.0.0.1:9443
[[ $(sha256sum /etc/maxpanel/{tls/key.pem,maxpanel.conf} /var/lib/maxpanel/state.json) == "$before" ]]
rm /tmp/fail-activation
maxpanel-ctl uninstall
[[ -f /var/lib/maxpanel/state.json && ! -f /usr/local/bin/maxpanel ]]
bash /release/offline.sh
# Exercise the generated install line and update with local, isolated fixtures.
repo=$(awk -F"'" '/^  repo=/{print $2;exit}' /release/install.sh)
export TEST_REPO=${repo:-test-owner/maxpanel}
version=$(awk -F"'" '/^  version=/{print $2;exit}' /release/install.sh)
sed -e "s|^  repo=.*|  repo='$TEST_REPO'|" -e "s|^  source_mode=.*|  source_mode='github'|" /release/install.sh >/tmp/online.sh
install -m 0755 /tests/fixtures/curl /usr/local/bin/curl
command_line=$(bash /generator.sh "$TEST_REPO" "$version" /tmp/online.sh)
bash -n -c "$command_line"
# There is no sudo inside the container. Record if the installer was invoked.
printf '%s\n' '#!/bin/bash' 'touch /tmp/elevated' 'exec "$@"' > /usr/local/bin/sudo
chmod 0755 /usr/local/bin/sudo
if TEST_PARTIAL=1 bash -c "$command_line"; then exit 1; fi
if TEST_CORRUPT=1 bash -c "$command_line"; then exit 1; fi
test ! -e /tmp/elevated
bash -c "$command_line"
test -e /tmp/elevated
if TEST_CORRUPT=1 maxpanel-ctl update; then exit 1; fi
if TEST_PARTIAL=1 maxpanel-ctl update; then exit 1; fi
sed "s|^  repo=.*|  repo='other-owner/example'|" /tmp/online.sh >/tmp/other.sh
if bash /tmp/other.sh; then exit 1; fi
systemctl is-active --quiet maxpanel
maxpanel-ctl update
echo "PASS one-command install, interrupted and mismatched downloads, publisher check"
[[ $(maxpanel-ctl setup-token) == "$token" ]]
grep -qx 'MP_PORT=9443' /etc/maxpanel/maxpanel.conf
grep -qx 'MP_SSH=2222' /etc/maxpanel/maxpanel.conf
MAXPANEL_PURGE_DATA=1 maxpanel-ctl uninstall
[[ ! -d /var/lib/maxpanel && ! -d /etc/maxpanel ]]
echo "PASS installer lifecycle, persistence, failed activation rollback, simulated online update and removal"
