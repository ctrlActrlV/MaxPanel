"""Verify authenticated hosting on an emulated CPU with a disposable catalog."""
import http.cookiejar
import json
from pathlib import Path
import secrets
import ssl
import subprocess
import sys
import time
import urllib.request

data, certificate, *emulator = sys.argv[1:]
assert Path("/.dockerenv").exists() and Path(data).is_relative_to("/tmp")
tls = ssl.create_default_context(cafile=certificate)
client = urllib.request.build_opener(
    urllib.request.HTTPSHandler(context=tls),
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def request(path, payload=None):
    body = json.dumps(payload).encode() if payload else None
    req = urllib.request.Request("https://127.0.0.1:9443/api/"+path, body, headers={
        "Content-Type":"application/json", "X-Requested-With":"maxpanel"})
    with client.open(req, timeout=45) as response:
        return json.load(response)


assert request("status")["needs_setup"]
token = subprocess.check_output([*emulator, "--data-dir", data, "--setup-token"], text=True).strip()
assert request("setup", dict(username="tester", password=secrets.token_hex(18),token=token))["ok"]
assert request("status")["hosting"]
catalog = request("hosting")
assert catalog["enabled"] and catalog["sites"] == [] and "nginx" in catalog["modules"]
assert request("hosting", dict(action="create",kind="static",domain=""))["accepted"]
for _ in range(25):
    state = request("hosting")
    if not state["job"]["running"]:
        break
    time.sleep(.2)
assert "domain" in state["job"]["error"] and not state["sites"]
