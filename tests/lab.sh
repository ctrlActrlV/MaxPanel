#!/usr/bin/env bash
# Test fixture. Run once in a disposable Debian or Ubuntu lab container.
set -euo pipefail
[[ -f /.dockerenv && -f /tmp/test-maxpanel && -f /release/maxpanel-linux-amd64 ]]
[[ ! -e /var/lib/maxpanel/state.json && ! -f /tmp/panel.pid ]]
mkdir -p /run/php /run/mysqld /etc/systemd/system
install -m 0755 /tests/lab-service.py /usr/local/bin/systemctl
install -m 0755 /tests/lab-service.py /usr/local/bin/systemd-run
if [[ ${MP_COLD:-0} == 1 ]]; then
  [[ ${MP_CAPACITY:-0} == 1 && -x /usr/sbin/policy-rc.d ]]
  [[ $(cat /sys/fs/cgroup/memory.max) == 536870912 && $(cat /sys/fs/cgroup/memory.swap.max) == 0 ]]
  for binary in nginx php mariadbd mysqld npm node gunicorn certbot; do
    if command -v "$binary" >/dev/null; then echo "Start with a fresh lab without $binary" >&2; exit 1; fi
  done
else
  chown mysql:mysql /run/mysqld
  # Match the distribution systemd RuntimeDirectoryMode.
  chmod 0755 /run/mysqld
  sed -i 's/worker_processes auto;/worker_processes 1;/' /etc/nginx/nginx.conf
  if command -v mariadbd >/dev/null; then
    sql=mariadb
    if ! test -d /var/lib/mysql/mysql; then mariadb-install-db --user=mysql --datadir=/var/lib/mysql >/tmp/db-init; fi
    server=(mariadbd)
  else
    sql=mysql
    server=(mysqld --mysqlx=OFF)
  fi
  if ! "$sql" -Nse 'SELECT 1' >/dev/null 2>&1; then
    "${server[@]}" --user=mysql --skip-networking --innodb-buffer-pool-size=32M --key-buffer-size=4M --performance-schema=OFF >/tmp/db.log 2>&1 </dev/null &
  fi
  for _ in {1..45}; do
    if "$sql" -Nse 'SELECT 1' >/dev/null 2>&1; then break; fi
    sleep 1
  done
  "$sql" -Nse "SELECT VERSION()"
fi

mkdir -p /tmp/backend
echo 'proxy response' >/tmp/backend/index.html
python3 -m http.server 17001 --bind 127.0.0.1 --directory /tmp/backend >/tmp/backend.log 2>&1 </dev/null &
install -m 0755 /release/maxpanel-linux-amd64 /usr/local/bin/maxpanel
maxpanel --init-tls /tmp/tls
umask 077
GOMEMLIMIT=32MiB GOMAXPROCS=2 maxpanel --hosting --listen 0.0.0.0:8443 --tls-cert /tmp/tls/cert.pem --tls-key /tmp/tls/key.pem >/tmp/panel.log 2>&1 </dev/null &
echo $! >/tmp/panel.pid
sleep 1; curl -fsS --cacert /tmp/tls/cert.pem https://127.0.0.1:8443/api/status
if [[ ${MP_COLD:-0} == 1 ]]; then python3 -B /tests/cold.py; fi
if [[ ${MP_LAB_SETUP_ONLY:-0} != 1 ]]; then python3 /tests/hosting.py; fi
