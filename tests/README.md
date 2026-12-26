# Qualification tests

Run these only on throwaway infrastructure. Use the release produced by `make release`.

- `make vet test` checks Go packages and shell templates. Run `shellcheck dist/install.sh dist/offline.sh tests/*.sh tests/fixtures/*` on the generated installers and test fixtures.
- `bash tests/install.sh` runs test containers with networking disabled. The systemctl fixture simulates service lifecycle while the installed binary serves HTTPS. The curl fixture supplies local assets to the exact generated one-line command and the update path. Interrupted and mismatched downloads must stop before installer execution. The fixture also checks publisher continuity.
- For browser checks, run the binary in an isolated test container with an empty data directory, TLS and executable copies of the systemctl, journalctl and ufw fixtures first on PATH. Publish to loopback only. With Playwright and Chromium available, run `node tests/ui.cjs` with MP_TEST_URL set to the loopback HTTPS URL and MP_TEST_TOKEN set to the guest's unused setup token. Optional CHROME_PATH and MP_SCREENSHOTS select a browser and an evidence directory. This test creates and changes the synthetic administrator. To exercise a slow firewall response, set `MP_TEST_SLOW_UFW=1` on both the test panel and the browser process. Only enable this option with the provided `ufw` fixture first on PATH in a disposable lab. It simulates a 32-second operation. Allow up to two additional 30-second authenticator periods. Each accepted code is consumed.

The system test checks the local brand assets, theme, keyboard shortcuts, chart controls, service and firewall actions, and account security across desktop and narrow screens. The hosting test below checks the six creation choices, alias search, status filter, site tabs and direct links to backups and databases.

## Website integration

Use a new disposable AMD64 Debian 12 container for each run. Run these commands from the source tree after building the release. The test mounts only the release and tests as read-only inputs and publishes only on loopback. It downloads packages, Node.js and WordPress. Do not mount host configuration, secrets, a database volume or the Docker socket.

```sh
lab=$(docker run -d --init --rm --cpus 1.5 --memory 1152m --pids-limit 448 \
  -p 127.0.0.1::8443 -v "$PWD/dist:/release:ro" -v "$PWD/tests:/tests:ro" \
  -e DEBIAN_FRONTEND=noninteractive golang:1.26-bookworm sleep 3600)
docker exec "$lab" apt-get update -qq
docker exec "$lab" apt-get install -y --no-install-recommends \
  nginx php-fpm php-cli php-mysql php-xml php-gd php-zip php-curl php-mbstring \
  nodejs npm python3-venv gunicorn \
  mariadb-server mariadb-client certbot curl ca-certificates
docker exec "$lab" touch /tmp/test-maxpanel
docker exec "$lab" bash /tests/lab.sh
```

The test requires a disposable machine. The lab script creates accounts and replaces service commands inside its container. It starts real Nginx, MariaDB, PHP-FPM, Node.js and Gunicorn processes. The systemctl and systemd-run fixtures handle process lifecycle. The certificate fixture checks the HTTP challenge path for each domain, then uses a local certificate. The test includes a rejected validation and checks that Nginx still serves the previous alias. It does not contact an ACME provider.

To repeat the six-site checks with a smaller memory budget after package installation, leave the lab running and the website list empty. The second pass reuses installed components and the downloaded Node release. The cgroup includes application processes and file cache. It shares the host kernel and does not include a full operating system.

```sh
docker update --memory=512m --memory-swap=512m "$lab"
docker exec "$lab" python3 /tests/hosting.py
docker exec "$lab" cat /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory.swap.max /sys/fs/cgroup/memory.events
```

After a successful run, test the browser with Playwright and Chromium on the Docker host. For a remote runner use an SSH tunnel bound to loopback. Keep the temporary password out of logs. The test starts with an empty site list.

```sh
port=$(docker port "$lab" 8443/tcp | cut -d: -f2)
MP_TEST_URL="https://127.0.0.1:$port" MP_LAB_PASSWORD="$(docker exec "$lab" cat /tmp/test-pw)" \
  MP_SCREENSHOTS="$PWD/browser-evidence" node tests/websites.cjs
```

Stop the container afterward with `docker stop "$lab"` even if a check failed. The container removes itself on exit.

## Additional hosting checks

Use a fresh disposable container and the same read-only mounts. The ARM and hosting suites require Python 3.10 or later in the test container. Pass `MP_LAB_SETUP_ONLY=1` when running lab.sh to start the services without immediately creating sites. Run each suite against an empty website list. Keep the test ports on loopback. Use Docker's `--init` to reap terminated processes during package installation and PHP reloads.

- For Ubuntu 24.04, use the distribution MySQL client and server packages in place of MariaDB. Install procps, tar, gzip and passwd as well. Test with `MP_WORDPRESS_PHP=8.3 MP_NODE_VERSION=24 python3 /tests/hosting.py`. The fixture reproduces the systemd runtime directory mode for the MySQL socket.
- For Debian 12, provision PHP 8.2 and 8.4 side by side from trusted, signed package sources inside the lab. Supply FPM, CLI, MySQL, XML, mbstring, curl, GD and ZIP for each. The shipped panel never adds repositories. Install the distribution pebble and openssl packages with certbot. Run `bash /tests/pebble.sh` once, then `python3 -u /tests/advanced.py`. With a single PHP version, use `MP_ACME_ONLY=1 python3 -u /tests/advanced.py` to run just the private certificate checks. A temporary private authority validates HTTP challenge responses on port 80. The tests verify hostnames and certificate serials over TLS, a forced renewal while paused, PHP version changes with an injected reload failure, and Node.js 24 recovery after an invalid entry file. Do not install this authority into the system trust store.
- Run `MP_NODE_VERSION=24 MP_WORDPRESS_PHP=8.4 MP_LOAD_SECONDS=120 python3 -u /tests/hosting.py` inside the Debian lab after lowering its memory limit as above. The optional load step uses three clients, each limited to ten loopback requests per second. It checks the status and response content across all six sites. This exercises small pages and synthetic applications. The 95th percentile is specific to the lab.
- Set `MP_TEST_RUNTIME_UI=1` on the browser command for additional WordPress, PHP 8.2 to 8.4, and Node 24 lifecycle checks in the configured Debian lab.
- Run `python3 /tests/transfers.py` with the lab running and its site list empty. This creates and removes a loopback HTTP and WebSocket proxy, then checks an 8 MiB upload, download, overwrite protection, archive rejection and access log.
- For MariaDB 12.3, a disposable companion database can run without network access. Share only its Unix socket directory with the lab. After stopping the fixture database, make the standard client socket path point at the companion socket. Verify the version using the local client and run the hosting suite. Keep the database data directory private to the companion and discard it after the check.

## Memory and restore failures

For a Debian 12 lab with the distribution PHP, dependencies installed, an empty catalog and a running private CA, set the 512 MiB memory and swap limits above. Run these checks inside the container.

```sh
python3 -Bu /tests/recovery.py
MP_CAPACITY=1 MP_LOAD_SECONDS=300 MP_NODE_VERSION=24 MP_WORDPRESS_PHP=8.2 python3 -Bu /tests/hosting.py
cat /sys/fs/cgroup/memory.events
```

The recovery test simulates a failed PHP reload and a Node.js application that exits on startup. It checks the original files, database row, service response, automatic backup and removal of temporary directories. Use only the supplied lab service fixture.

The capacity test requires cgroup v2 and zero swap. It imports 8,192 rows of 1 KiB, changes the site and restores it while all six websites are present. It samples the panel process RSS, anonymous memory and total cgroup usage every 100 ms. The cgroup includes file cache and test clients. Peaks can occur at different times. Short spikes can fall between samples. Inspect OOM counters for the entire run. A short test cannot determine how many production sites will fit.

## ARM and systemd guest

Mount the release directory at /release and the tests at /tests, both read only, inside a clean AMD64 Debian 12 container with qemu-user, curl, qemu-system-x86, genisoimage and the usual Debian package tools. No KVM or privileged mode is required. Run `bash /tests/arm.sh` with an empty temporary data directory in a disposable container as its root user. Pass a different release directory as the first argument to arm.sh when needed. It verifies HTTPS, administrator setup, access to the hosting catalog and rejection of an invalid domain on ARMv6, ARMv7 and ARM64.

For the 512 MiB systemd test, use a fresh working directory under /tmp in that container. Download the Debian 12 genericcloud AMD64 QCOW2 image and verify its checksum against a trusted Debian manifest. Use matching Debian 12 package sources to prepare a guest-only package repository. Package dependencies can change with the image.

```sh
mkdir -p /tmp/pkgs
cd /tmp/pkgs
apt-get update -qq
apt-get download iproute2 libbpf1 libcap2-bin libelf1 libmnl0 libpcre2-8-0 libxtables12 nginx-common nginx
# Optional firewall check with a disposable serial console
apt-get download ufw iptables libip6tc2 libip4tc2 libnetfilter-conntrack3 libnfnetlink0 libnftnl11
# Optional PHP-FPM check alongside the static site
apt-get download php-common php8.2-cli php8.2-common php8.2-fpm php8.2-opcache php8.2-readline \
  libargon2-1 libedit2 libmagic-mgc libmagic1 libsodium23 libxml2 libicu72 libbsd0 libmd0 ucf \
  media-types psmisc sensible-utils libssl3 libstdc++6
# Optional service checks, only inside this isolated guest
apt-get download redis-server redis-tools libatomic1 libjemalloc2 liblzf1 lsb-base
apt-get download docker.io containerd runc tini iptables libip6tc2 libnetfilter-conntrack3 libnfnetlink0 libnftnl11 libdevmapper1.02.1
bash /tests/vm.sh /tmp/debian-12-genericcloud-amd64.qcow2
```

The cloud-init guest uses a temporary snapshot, one emulated CPU, restricted user networking for local DHCP and a read-only NoCloud disk. The guest installs Nginx through MaxPanel from the staged packages. If the PHP-FPM package is staged, the guest preinstalls PHP before asking MaxPanel to create a PHP website. Expected results include `MPGUEST PASS` and `MPGUEST exit=0`. Stop the disposable container afterward. Never execute guest.sh directly on your host.

To test an upgrade, separately mount one verified previous installer under /tests/prior/ with its original filename, for example maxpanel-v0.3.2.run. You can also pass an alternate release directory and previous release directory as the second and third arguments to vm.sh. The VM installs the previous version first, creates and serves an uploaded page, upgrades in place and verifies the administrator, site ID and content. It then backs up the site, replaces and restores a file and checks the private panel archive. Staging UFW enables an additional guest-only firewall check for the management ports and rule changes. The optional PHP phase also checks 90 requests with three clients. Staging Redis and Docker enables extra package and service checks. The Docker check only queries the guest daemon. No host socket, privileged container, real workload or outside network is involved.
