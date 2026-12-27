#!/bin/bash
# Cloud-init user data for a disposable Debian guest without external networking.
set -euo pipefail
# Never register the poweroff handler or change APT on an ordinary host.
[[ -b /dev/disk/by-label/cidata ]] || { echo "Use tests/vm.sh in a disposable guest." >&2; exit 2; }
mkdir -p /mnt/seed
mount -o ro /dev/disk/by-label/cidata /mnt/seed
if ! grep -qx 'instance-id: mp-vm' /mnt/seed/meta-data || [[ ! -f /mnt/seed/pkgs/Packages || ! -f /mnt/seed/mp.run ]]; then
  umount /mnt/seed
  exit 2
fi
exec >/dev/console 2>&1
trap 'echo "MPGUEST exit=$?"; systemctl --no-block poweroff' EXIT
echo "MPGUEST boot"
grep -E '^(MemTotal|MemAvailable|SwapTotal)' /proc/meminfo
arch=$(dpkg --print-architecture)
if [[ -f /mnt/seed/architecture ]]; then
  [[ $arch == "$(cat /mnt/seed/architecture)" ]]
fi
echo "MPGUEST architecture $arch $(uname -m)"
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
import urllib.error
import urllib.parse
import urllib.request
import tarfile
import tempfile
from http.cookiejar import CookieJar

ctx = ssl.create_default_context(cafile="/etc/maxpanel/tls/cert.pem")
opener = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx),
                                      urllib.request.HTTPCookieProcessor(CookieJar()))
def request(path, payload=None, method=None):
    body = json.dumps(payload).encode() if payload else None
    req = urllib.request.Request("https://127.0.0.1:8443/api/" + path, body,
                                 {"X-Requested-With":"maxpanel","Content-Type":"application/json"}, method=method)
    with opener.open(req, timeout=120 if path=="firewall/toggle" else 45) as response:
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
def upload(data):
    req=urllib.request.Request("https://127.0.0.1:8443/api/hosting/files?action=upload&path=index.html&replace=yes&id="+sid,
                               data,headers={"X-Requested-With":"maxpanel"})
    assert json.load(opener.open(req, timeout=45))["ok"]
upload(b"MaxPanel live")
assert read_site()==b"MaxPanel live"
if Path("/mnt/seed/prior.run").exists():
    before=request("status")["version"]
    assert before==Path("/mnt/seed/prior.version").read_text().strip(),before
    subprocess.run(["bash","/mnt/seed/mp.run"],check=True,stdout=subprocess.DEVNULL)
    assert request("login",dict(username="tester", password=password))["ok"]
    after=request("status")["version"]
    assert after!=before and request("hosting")["sites"][0]["id"]==sid
    assert read_site()==b"MaxPanel live"
    print("MPGUEST upgrade with active site PASS",before,after,flush=True)
job(dict(action="backup",id=sid))
snapshot=request("hosting/details?id="+sid)["backups"][0]
upload(b"After backup")
assert read_site()==b"After backup"
job(dict(action="restore",id=sid,backup=snapshot,confirm=domain))
time.sleep(1)
assert read_site()==b"MaxPanel live"
with tempfile.TemporaryDirectory() as folder:
    subprocess.run(["maxpanel-ctl","backup"],check=True,cwd=folder,stdout=subprocess.DEVNULL)
    archive,=Path(folder).glob("maxpanel-*.tar.gz")
    assert not (archive.stat().st_mode & 0o077)
    with tarfile.open(archive) as tar:
        names=tar.getnames()
        assert "var/lib/maxpanel/state.json" in names
        assert "var/lib/maxpanel/hosting/sites/"+sid+".json" in names
        assert "etc/maxpanel/maxpanel.conf" in names
print("MPGUEST real Nginx, upload, website restore and private panel backup PASS",flush=True)

if any(Path("/mnt/seed/pkgs").glob("ufw_*.deb")):
    assert Path("/mnt/seed/meta-data").read_text().startswith("instance-id: mp-vm")
    subprocess.run(["apt-get","install","-y","--no-install-recommends","ufw"],
                   env={**os.environ,"DEBIAN_FRONTEND":"noninteractive"},check=True)
    def rejected(path, payload=None, method=None):
        try:
            request(path,payload,method)
        except urllib.error.HTTPError as err:
            assert err.code==400,err.code
            return
        raise AssertionError("unsafe firewall change accepted")
    def rule_url(rule):
        return "firewall/rule?"+urllib.parse.urlencode(dict(number=rule["number"],rule=rule["raw"]))
    status=request("firewall")
    assert status["available"] and not status["active"] and not status.get("problem"), status
    ports=[status["ssh_port"],status["panel_port"]]
    assert ports==[22,8443],ports
    for port in ports:
        rejected("firewall/toggle",dict(enable=True))
        rejected("firewall/rule",dict(action="deny",port=port,proto="tcp"))
        assert request("firewall/rule",dict(action="allow",port=port,proto="tcp"))["ok"]
    start=time.monotonic()
    try:
        assert request("firewall/toggle",dict(enable=True))["ok"]
        print("MPGUEST UFW enabled in",round(time.monotonic()-start,1),"seconds",flush=True)
    except urllib.error.HTTPError as error:
        print("MPGUEST UFW enable failed", error.read(700), flush=True)
        subprocess.run(["ufw","show","added"], timeout=30)
        subprocess.run(["ufw","status","numbered"], timeout=30)
        raise
    assert request("firewall/rule",dict(action="allow",port=8081,proto="tcp"))["ok"]
    status=request("firewall")
    assert status["active"],status
    for port in ports:
        rule=next(r for r in status["rules"] if r["raw"].startswith(str(port)+"/tcp"))
        assert rule["protected"]
        rejected(rule_url(rule),method="DELETE")
    rule=next(r for r in status["rules"] if r["raw"].startswith("8081/tcp"))
    assert not rule["protected"]
    assert request(rule_url(rule),method="DELETE")["ok"]
    assert all(r["raw"]!=rule["raw"] for r in request("firewall")["rules"])
    assert request("firewall/toggle",dict(enable=False))["ok"]
    assert not request("firewall")["active"]
    print("MPGUEST real UFW enable, management port protection, add, remove and disable PASS",flush=True)
if Path("/mnt/seed/guest_acme.py").exists():
    import sys
    sys.path.insert(0, "/mnt/seed")
    import guest_acme
    guest_acme.exercise(job, request)
print("MPGUEST hosting RSS bytes",request("metrics")["panel_rss"],flush=True)
cold_db = Path("/mnt/seed/cold-db").exists()
if cold_db or any(Path("/mnt/seed/pkgs").glob("php8.2-fpm_*.deb")):
    if cold_db:
        for module in ("php", "database"):
            assert not request("hosting")["modules"][module]
            job(dict(action="install", module=module))
            assert request("hosting")["modules"][module]
        settings = subprocess.check_output(["mariadb", "-Nse",
            "SELECT @@innodb_buffer_pool_size,@@key_buffer_size,@@max_connections,@@performance_schema"])
        assert settings.split() == [b"33554432", b"4194304", b"20", b"0"], settings
        print("MPGUEST cold PHP and MariaDB with low-memory defaults PASS", flush=True)
    else:
        print("MPGUEST adding local PHP runtime",flush=True)
        with open("/tmp/php-install.log", "wb") as log:
            result=subprocess.run(["apt-get","install","-y","--no-install-recommends","php8.2-fpm"],
                                  env={**os.environ,"DEBIAN_FRONTEND":"noninteractive"},
                                  stdout=log, stderr=subprocess.STDOUT)
        if result.returncode:
            subprocess.run(["tail","-15","/tmp/php-install.log"])
            raise RuntimeError("PHP package setup failed")
    php_domain="php.example.test"
    php_id=job(dict(action="create",domain=php_domain,kind="php",database=cold_db,runtime="" if cold_db else "8.2"))
    if cold_db:
        def sql(query):
            return subprocess.check_output(["mariadb","-N",php_id,"-e",query]).strip()
        sql("CREATE TABLE sample (n int); INSERT INTO sample VALUES (512)")
        job(dict(action="backup",id=php_id))
        snapshot=request("hosting/details?id="+php_id)["backups"][0]
        sql("UPDATE sample SET n=0")
        job(dict(action="restore",id=php_id,backup=snapshot,confirm=php_domain))
        assert sql("SELECT n FROM sample")==b"512"
        print("MPGUEST PHP site database backup and restore PASS",flush=True)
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
if Path("/mnt/seed/guest_access.py").exists():
    import sys
    sys.path.insert(0, "/mnt/seed")
    import guest_access
    guest_access.exercise()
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
