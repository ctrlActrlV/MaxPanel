"""Run in the isolated Docker labs only. Exercises actual virtual hosts via loopback."""
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import ssl
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

assert Path("/tmp/test-maxpanel").exists() and Path("/.dockerenv").exists()
ctx=ssl.create_default_context(cafile="/tmp/tls/cert.pem")
jar=http.cookiejar.CookieJar()
client=urllib.request.build_opener(urllib.request.HTTPSHandler(context=ctx),urllib.request.HTTPCookieProcessor(jar))
def api(path="hosting",body=None,raw=False):
    data=json.dumps(body).encode() if isinstance(body,dict) else body
    req=urllib.request.Request("https://127.0.0.1:8443/api/"+path,data,headers={"Content-Type":"application/json","X-Requested-With":"maxpanel"})
    with client.open(req,timeout=60) as resp:
        return resp.read() if raw else json.load(resp)

def job(action,**fields):
    api(body=dict(action=action,**fields))
    for _ in range(1600):
        time.sleep(.2)
        state=api()["job"]
        if not state["running"]:
            assert not state.get("error"),state
            print("PASS",action,fields.get("kind", ""),fields.get("domain", ""),flush=True)
            return state.get("id")
    raise TimeoutError(action)

def site(domain,needle,secure=False):
    url=("https" if secure else "http")+"://127.0.0.1/"
    cmd=["curl","-fsS","--max-time","6","-H","Host: "+domain]
    if secure: cmd+=["--cacert","/tmp/tls/cert.pem"]
    for _ in range(25):
        result=subprocess.run(cmd+[url],capture_output=True)
        if needle in result.stdout: return
        time.sleep(.25)
    raise RuntimeError((domain,result.returncode,result.stderr[:120],result.stdout[:120]))

pwfile=Path("/tmp/test-pw")
if api("status")["needs_setup"]:
    pwfile.write_text(secrets.token_hex(22))
    api("setup",dict(token=subprocess.check_output(["maxpanel","--setup-token"],text=True).strip(),username="tester",password=pwfile.read_text()))
else:
    api("login",dict(username="tester",password=pwfile.read_text()))

def provision(kind,**kwargs):
    domain=kind+".example.test"
    for s in api()["sites"]:
        if s["domain"]==domain: return s["id"]
    return job("create",kind=kind,domain=domain,**kwargs)
def file(id,action,path=".",body=None,replace="no"):
    return api("hosting/files?"+urllib.parse.urlencode(dict(id=id,action=action,path=path,replace=replace)),body)
def reject(fn):
    try: fn()
    except urllib.error.HTTPError as e:
        assert e.code==400
        return
    raise AssertionError("invalid operation accepted")
