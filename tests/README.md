# Qualification tests

Run these only on throwaway infrastructure. Use the release produced by `make release`.

- `make vet test` checks Go packages and shell templates. Run `shellcheck dist/install.sh dist/offline.sh tests/*.sh tests/fixtures/*` on the generated installers and test fixtures.
- `bash tests/install.sh` runs test containers with networking disabled. The systemctl fixture simulates service lifecycle while the installed binary serves HTTPS. The curl fixture supplies local assets to the exact generated one-line command and the update path. Interrupted and mismatched downloads must stop before installer execution. The fixture also checks publisher continuity.
- For browser checks, run the binary in an isolated test container with an empty data directory, TLS and executable copies of the systemctl, journalctl and ufw fixtures first on PATH. Publish to loopback only. With Playwright and Chromium available, run `node tests/ui.cjs` with MP_TEST_URL set to the loopback HTTPS URL and MP_TEST_TOKEN set to the guest's unused setup token. Optional CHROME_PATH and MP_SCREENSHOTS select a browser and an evidence directory. This test creates and changes the synthetic administrator. To exercise a slow firewall response, set `MP_TEST_SLOW_UFW=1` on both the test panel and the browser process. Only enable this option with the provided `ufw` fixture first on PATH in a disposable lab. It simulates a 32-second operation. Allow up to two additional 30-second authenticator periods. Each accepted code is consumed.

The system test checks the local brand assets, theme, keyboard shortcuts, chart controls, service and firewall actions, and account security across desktop and narrow screens. The hosting test below checks the six creation choices, alias search, status filter, site tabs and direct links to backups and databases.

## Page navigation and setup

Run `node tests/setup.cjs` with Playwright and Chromium available. This test serves the working tree’s UI through Playwright interception with synthetic requests. It covers both themes, all six site types, keyboard navigation, validation, overloaded lists, a missing site, duplicate ownership, an unavailable package, a lost POST response and reload while a job is active. Its certificate failure is simulated. Set CHROME_PATH for a system browser and MP_SCREENSHOTS for optional evidence.

In the real hosting lab, `tests/websites.cjs` also exercises file edits and refresh, partial upload failure, domain edits, SQL import failure and success, credential clearing and recovery of a local backup. The browser account is synthetic. Do not point these tests at a live panel.

Before starting Pebble, run `python3 -B /tests/validation.py` in an empty Debian hosting lab with PHP installed. This checks the job field and zero-based alias index, unsupported PHP, and recovery of an HTTP site after a simulated certificate failure. It creates and deletes only synthetic sites.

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

## Cold package installation and longer traffic

Start a new lab with the **Website integration** mounts. Use `--cpus 1 --memory 512m --memory-swap 512m` in place of its CPU and memory options. Keep Debian's policy-rc.d in place. Skip the dependency installation block and run these commands instead.

```sh
docker exec "$lab" touch /tmp/test-maxpanel
docker exec -e MP_COLD=1 -e MP_CAPACITY=1 -e MP_LAB_SETUP_ONLY=1 "$lab" bash /tests/lab.sh
docker exec -e MP_CAPACITY=1 -e MP_NODE_VERSION=24 -e MP_WORDPRESS_PHP=8.2 \
  -e MP_WORKLOAD_SECONDS=600 "$lab" python3 -Bu /tests/hosting.py
docker exec "$lab" cat /sys/fs/cgroup/memory.events
docker stop "$lab"
```

The first pass requires an empty Debian 12 lab. It asks MaxPanel to install Nginx, PHP, MariaDB, Node.js with npm, Python hosting tools and Certbot through APT. It verifies the live MariaDB buffer sizes, connection limit and performance schema setting. The Docker fixture starts native daemons and runs real APT commands within the container cap. It does not reproduce the per-service systemd limits or distribution service startup during package installation.

The second pass runs the six hosting checks and 8 MiB database recovery test. The optional workload accepts 30 to 900 seconds. It creates 160 synthetic posts with metadata as the WordPress user and installs a small must-use plugin that queries recent titles. Three loopback clients rotate through the sites, including WordPress search, posts and the front page. While they run, the test updates a SQL row, takes WordPress backups and checks panel metrics. It restores the last backup and verifies the plugin output. Use a new lab after an interrupted run. The backup files, accounts and generated content are disposable.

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

For an ARM64 systemd guest, install `qemu-system-arm` and `qemu-efi-aarch64` in the disposable emulator container. Verify the Debian 12 genericcloud **arm64** image. Use only matching ARM64 or architecture-independent packages. In a new directory with an empty /tmp/pkgs, the following prepares a dependency set without relying on the emulator's installed AMD64 packages.

```sh
dpkg --add-architecture arm64
apt-get update -qq
mkdir -p /tmp/arm-debs/partial /tmp/pkgs
apt-get -o APT::Architecture=arm64 -o Dir::State::status=/dev/null \
  -o Dir::Cache::archives=/tmp/arm-debs -y -d --no-install-recommends install \
  nginx:arm64 ca-certificates php8.2-fpm:arm64 php8.2-cli:arm64 php8.2-mysql:arm64 \
  php8.2-xml:arm64 php8.2-gd:arm64 php8.2-zip:arm64 php8.2-curl:arm64 php8.2-mbstring:arm64
cp /tmp/arm-debs/*.deb /tmp/pkgs/
MP_VM_ARCH=arm64 bash /tests/vm.sh /tmp/debian-12-genericcloud-arm64.qcow2
```

The guest checks the package architecture before installation. The virtual Cortex-A72 uses UEFI and a serial console. Physical Raspberry Pi firmware, storage and Raspberry Pi OS repositories need separate checks.

To test an upgrade, separately mount one verified previous installer under /tests/prior/ with its original filename, for example maxpanel-v0.3.2.run. You can also pass an alternate release directory and previous release directory as the second and third arguments to vm.sh. The VM installs the previous version first, creates and serves an uploaded page, upgrades in place and verifies the administrator, site ID and content. It then backs up the site, replaces and restores a file and checks the private panel archive. Staging UFW enables an additional guest-only firewall check for the management ports and rule changes. The optional PHP phase also checks 90 requests with three clients. Staging Redis and Docker enables extra package and service checks. The Docker check only queries the guest daemon. No host socket, privileged container, real workload or outside network is involved.

## Optional Debian 13 guest checks

Use the matching Debian 13 AMD64 genericcloud image, checksum and package sources in an empty emulator container. The following stages dependencies from the distribution without installing them on the emulator. Run it as root inside the disposable container with the same test and release mounts as the Debian 12 guest. Keep restricted guest networking enabled.

```sh
mkdir -p /tmp/pkgs/partial /tmp/guest-state
touch /tmp/guest-state/status
apt-get update -qq
apt-get -o Dir::State::status=/tmp/guest-state/status -o Dir::Cache::archives=/tmp/pkgs \
  -y -d --no-install-recommends install nginx ca-certificates ufw openssl pebble certbot \
  mariadb-server mariadb-client php-fpm php-cli php-mysql php-xml php-gd php-curl php-zip php-mbstring
MP_GUEST_ACME=1 MP_GUEST_DATABASE=1 bash /tests/vm.sh /tmp/debian-13-genericcloud-amd64.qcow2
```

- `MP_GUEST_ACME=1` stages a private Pebble test. Inside the VM, Certbot uses a local directory endpoint and a private CA bundle. The test checks the certificate Nginx serves, runs the renewal service before the certificate is due, then brings the renewal window and the systemd timer forward. The serial must change while the site is paused. The test changes only guest configuration and does not use a public CA or public DNS.
- `MP_GUEST_DATABASE=1` installs PHP and MariaDB using the panel's package jobs, checks the live database settings and restores a database row on a PHP site. It requires the distribution metapackages above. Leave it off for the smaller Debian 12 PHP-only fixture.


## Access recovery and calendar renewal

Use the Debian 13 cloud VM setup above. Stage `openssh-server` and `openssh-client` along with `nginx ca-certificates ufw openssl pebble certbot`. The Debian 13 genericcloud image already includes the SSH service and iproute2. Keep the VM on restricted user networking. Only the seed created by vm.sh may run these guest tests. Do not run guest.sh on the emulator host.

```sh
MP_GUEST_ACME=calendar MP_GUEST_ACCESS=1 bash /tests/vm.sh /tmp/debian-13-genericcloud-amd64.qcow2 /release
```

- **Calendar renewal** requires a candidate with the certificate details API. A private Pebble issuer grants a 90-day certificate for a synthetic name. Compare the additional `certificate=1` detail with the HTTPS peer. Certbot should skip the early check. The VM removes the timer's random delay of up to 12 hours, retains Debian's calendar and Certbot's expiry policy, then advances its own clock to just before noon on day 70. The timer must fire, and Nginx must present a new trusted serial while the website is paused. The guest restores its clock before deleting the site. This is an emulation of elapsed time.
- **Access recovery** requires the v0.5.1 helper. A private network namespace first reaches the panel from an allowed address. After the client moves to another test address, direct HTTPS must fail. A guest-only, non-admin SSH identity exercises the exact loopback tunnel settings printed by `maxpanel-ctl doctor`. A separate test filter then blocks the SSH and panel ports together. The guest's independent control path removes that filter and verifies both ports again. No outside user, provider console or public firewall participates.

## Public renewal evidence

For a site you administer, use a separate client with Python 3, a trusted CA store and direct access to the origin website. Replace the example hostname with your own. Run the first line after issuance. Run the second after a normal scheduled renewal.

```sh
python3 tests/check_certificate.py shop.example.com --record first.json
python3 tests/check_certificate.py shop.example.com --compare first.json
```

Each command checks a single TLS connection on 443 with hostname and chain verification. It never starts Certbot or changes server configuration. Keep the baseline outside the checkout. The tool refuses to overwrite it. Compare returns 0 for a different leaf with a later expiry, 2 for the same leaf and 1 for a failed check. Argument errors also use 2, so read the message. A proxy or CDN can supply its own certificate. Compare with the origin's certificate and the successful scheduled service log before attributing the change to Certbot.
