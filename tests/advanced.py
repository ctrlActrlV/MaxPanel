"""Private ACME, live PHP switching and Node service recovery in the Debian lab."""
from pathlib import Path
import os
import subprocess
import time
import ssl
import socket
from lab_api import api, file, job, provision, site

pebble = Path("/tmp/mp-pebble")
assert (pebble/"root.pem").is_file() and not api()["sites"]
if not os.getenv("MP_ACME_ONLY"):
    assert {"8.2", "8.4"}.issubset(api()["php"])


def expect_failure(action, **params):
    try:
        job(action, **params)
    except AssertionError as exc:
        assert isinstance(exc.args[0], dict) and exc.args[0].get("error")
    else:
        raise AssertionError("expected failure: "+action)


def cert_serial(host):
    ca = ssl.create_default_context(cafile=str(pebble/"root.pem"))
    with socket.create_connection(("127.0.0.1",443), timeout=8) as raw:
        with ca.wrap_socket(raw,server_hostname=host) as sock:
            return sock.getpeercert()["serialNumber"]


host="ssl.example.test"
email="admin@example.test"
sid=job("create",kind="static",domain=host,tls=True,email=email)
lineage="maxpanel-"+sid
first=cert_serial(host)
job("domains",id=sid,aliases=["www."+host])
time.sleep(.5)
second=cert_serial("www."+host)
assert first != second and second==cert_serial(host)
job("domains",id=sid,aliases=["new."+host])
time.sleep(.5)
third=cert_serial("new."+host)
assert third != second and third==cert_serial(host)
job("pause",id=sid)
subprocess.run(["certbot","renew","--non-interactive","--no-random-sleep-on-renew",
                "--force-renewal","--cert-name",lineage,"--server","https://127.0.0.1:14000/dir"],
               check=True,env=dict(os.environ,REQUESTS_CA_BUNDLE=str(pebble/"ca.pem")))
time.sleep(.6)
assert cert_serial("new."+host) != third
job("resume",id=sid)
job("delete",id=sid,confirm=host)
assert not (Path("/etc/letsencrypt/renewal")/(lineage+".conf")).exists()
print("PASS Certbot HTTP-01, verified TLS names, alias replacement, renewal while paused, Nginx reload and removal")

if os.getenv("MP_ACME_ONLY"):
    raise SystemExit(0)

php=provision("php",runtime="8.2")
other=job("create",kind="php",domain="second.example.test",runtime="8.4")
for key in (php,other):
    file(key,"upload","index.php",b"<?php echo PHP_VERSION;","yes")
site("php.example.test",b"8.2.")
site("second.example.test",b"8.4.")
failure=Path("/tmp/mp-fail-php8.2-fpm")
failure.touch()
expect_failure("runtime",id=php,runtime="8.4")
assert not failure.exists()
assert api("hosting/details?id="+php)["site"]["runtime"]=="8.2"
assert not (Path("/etc/php/8.4/fpm/pool.d")/(php+".conf")).exists()
site("php.example.test",b"8.2.")
print("PASS failed PHP reload restored previous version and removed new pool")
for version in ("8.4","8.2"):
    job("runtime",id=php,runtime=version)
    site("php.example.test",version.encode()+b".")
    site("second.example.test",b"8.4.")
    assert len(list(Path("/etc/php").glob("*/fpm/pool.d/"+php+".conf")))==1
job("delete",id=php,confirm="php.example.test")
job("delete",id=other,confirm="second.example.test")
print("PASS two simultaneous PHP versions and live changes")

node=provision("node",runtime="24",entry="npm start")
file(node,"upload","server.js",b"""require("http").createServer((req,res)=>{
  res.end(process.version)
}).listen(process.env.PORT, "127.0.0.1");
""","yes")
job("dependencies",id=node)
site("node.example.test",b"v24.")
expect_failure("runtime",id=node,runtime="24",entry="missing.js")
site("node.example.test",b"v24.")
job("pause",id=node)
job("resume",id=node)
site("node.example.test",b"v24.")
job("delete",id=node,confirm="node.example.test")
print("PASS Node.js 24, npm start, rollback after missing entry, pause and resume")
