#!/bin/bash
# Cloud-init user data for a disposable Debian guest without external networking.
set -euo pipefail
exec >/dev/ttyS0 2>&1
trap 'echo "MPGUEST exit=$?"; systemctl --no-block poweroff' EXIT
echo "MPGUEST boot"
grep -E '^(MemTotal|MemAvailable)' /proc/meminfo
mkdir -p /mnt/seed
mount -o ro /dev/disk/by-label/cidata /mnt/seed
# Guest-only, use the Debian packages copied onto the read-only NoCloud disk.
test -f /mnt/seed/pkgs/Packages
mkdir /tmp/original-sources
for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do
  if [[ -f $f ]]; then mv "$f" /tmp/original-sources/; fi
done
printf 'deb [trusted=yes] file:/mnt/seed/pkgs ./\n' > /etc/apt/sources.list
if [[ -e /mnt/seed/prior.run ]]; then bash /mnt/seed/prior.run | cat; else bash /mnt/seed/mp.run | cat; fi
systemctl is-enabled maxpanel
systemctl is-active maxpanel
systemctl show maxpanel -p MemoryMax -p MemoryCurrent -p MainPID
maxpanel --check --tls-cert /etc/maxpanel/tls/cert.pem --listen 127.0.0.1:8443
echo "MPGUEST HTTPS verified"
python3 - <<'PY'
import json
import os
from pathlib import Path
import secrets
import ssl
import subprocess
import urllib.request
from http.cookiejar import CookieJar

ctx = ssl.create_default_context(cafile="/etc/maxpanel/tls/cert.pem")
opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx),
                                      urllib.request.HTTPCookieProcessor(CookieJar()))
def request(path, payload=None):
    body = json.dumps(payload).encode() if payload else None
    req = urllib.request.Request("https://127.0.0.1:8443/api/" + path, body,
                                 {"X-Requested-With":"maxpanel","Content-Type":"application/json"})
    with opener.open(req, timeout=45) as response:
        return json.load(response)

assert request("status")["needs_setup"]
token = subprocess.check_output(["maxpanel-ctl", "setup-token"], text=True).strip()
password=secrets.token_hex(18)
assert request("setup", dict(token=token, username="tester", password=password))["ok"]
services = request("services")["services"]
assert any(s["name"]=="maxpanel.service" and s["protected"] for s in services)
assert request("services/logs?name=maxpanel.service")["logs"]
assert request("processes")["processes"]
metrics = request("metrics")
assert 300 < metrics["mem_total_bytes"] / 2**20 <= 512
print("MPGUEST services", len(services), "panel RSS bytes", metrics["panel_rss"],flush=True)
import time
def job(payload):
    request("hosting",payload)
    last=""
    for attempt in range(600):
        time.sleep(1)
        job=request("hosting")["job"]
        if last!=job["step"]:
            print("MPGUEST step",job["step"],flush=True)
            last=job["step"]
        if not job["running"]:
            assert not job.get("error"),job
            return job.get("id")
    raise RuntimeError("timeout")
assert request("hosting")["enabled"]
domain="maxpanel.example.test"
sid=job(dict(action="create",domain=domain,kind="static"))
def read_site():
    return urllib.request.urlopen(urllib.request.Request("http://127.0.0.1/",headers={"Host":domain})).read()
time.sleep(1)
assert domain.encode() in read_site()
req=urllib.request.Request("https://127.0.0.1:8443/api/hosting/files?action=upload&path=index.html&replace=yes&id="+sid,b"MaxPanel live",headers={"X-Requested-With":"maxpanel"})
assert json.load(opener.open(req))["ok"]
assert read_site()==b"MaxPanel live"
if Path("/mnt/seed/prior.run").exists():
    before=request("status")["version"]
    assert before=="v0.3.1",before
    subprocess.run(["bash","/mnt/seed/mp.run"],check=True,stdout=subprocess.DEVNULL)
    assert request("login",dict(username="tester", password=password))["ok"]
    after=request("status")["version"]
    assert after!=before and request("hosting")["sites"][0]["id"]==sid
    assert read_site()==b"MaxPanel live"
    print("MPGUEST upgrade with active site PASS",before,after,flush=True)
job(dict(action="backup",id=sid))
print("MPGUEST real Nginx, website, upload and backup PASS",flush=True)
print("MPGUEST hosting RSS bytes",request("metrics")["panel_rss"],flush=True)
if any(Path("/mnt/seed/pkgs").glob("php8.2-fpm_*.deb")):
    print("MPGUEST adding local PHP runtime",flush=True)
    with open("/tmp/php-install.log", "wb") as log:
        result=subprocess.run(["apt-get","install","-y","--no-install-recommends","php8.2-fpm"],
                              env={**os.environ,"DEBIAN_FRONTEND":"noninteractive"},
                              stdout=log, stderr=subprocess.STDOUT)
    if result.returncode:
        subprocess.run(["tail","-15","/tmp/php-install.log"])
        raise RuntimeError("PHP package setup failed")
    php_domain="php.example.test"
    php_id=job(dict(action="create",domain=php_domain,kind="php",runtime="8.2"))
    req=urllib.request.Request("https://127.0.0.1:8443/api/hosting/files?action=upload&path=index.php&replace=yes&id="+php_id,
                               b"<?php echo 'Live PHP '.PHP_MAJOR_VERSION;",headers={"X-Requested-With":"maxpanel"})
    assert json.load(opener.open(req))["ok"]
    time.sleep(2)
    with urllib.request.urlopen(urllib.request.Request("http://127.0.0.1/",headers={"Host":php_domain})) as page:
        assert page.read()==b"Live PHP 8"
    assert read_site()==b"MaxPanel live"
    print("MPGUEST PHP and static PASS, panel RSS bytes",request("metrics")["panel_rss"],flush=True)
    subprocess.run(["grep","-E","^(MemAvailable|SwapTotal)","/proc/meminfo"],check=True)
    from concurrent.futures import ThreadPoolExecutor
    def visit(n):
        if n % 2 == 0:
            assert read_site()==b"MaxPanel live"
        else:
            with urllib.request.urlopen(urllib.request.Request("http://127.0.0.1/",headers={"Host":php_domain}),timeout=15) as page:
                assert page.read()==b"Live PHP 8"
    with ThreadPoolExecutor(3) as pool:
        list(pool.map(visit,range(90)))
    print("MPGUEST 90 HTTP checks with 3 clients PASS",flush=True)
    job(dict(action="delete",id=php_id,confirm=php_domain))
job(dict(action="delete",id=sid,confirm=domain))
for module,package,unit in [("redis","redis-server","redis-server"),("docker","docker.io","docker")]:
    if not any(Path("/mnt/seed/pkgs").glob(package+"_*.deb")):
        continue
    print("MPGUEST optional component",module,flush=True)
    job(dict(action="install",module=module))
    assert request("hosting")["modules"][module]
    subprocess.run(["systemctl","is-active",unit],check=True)
    if module=="redis":
        assert subprocess.check_output(["redis-cli","ping"]).strip()==b"PONG"
    else:
        subprocess.run(["docker","info","--format","{{.ServerVersion}}"],check=True,timeout=45)
    print("MPGUEST optional",module,"PASS",flush=True)
    subprocess.run(["grep","-E","^(MemAvailable|SwapTotal)","/proc/meminfo"],check=True)
PY
printf '%s\n' "synthetic recovery password" "synthetic recovery password" | maxpanel-ctl reset-password
sleep 2
systemctl is-active maxpanel
bash /mnt/seed/mp.run | cat
[[ "$(maxpanel-ctl setup-token)" == "Administrator already configured." ]]
systemctl show maxpanel -p MemoryCurrent
maxpanel-ctl uninstall
[[ -f /var/lib/maxpanel/state.json && ! -e /usr/local/bin/maxpanel ]]
echo "MPGUEST PASS"
