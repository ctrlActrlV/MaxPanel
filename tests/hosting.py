"""Exercise six websites on a disposable, empty lab instance."""
import io
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import time
import zipfile
import capacity
from lab_api import api, file, job, provision, reject, site
assert not api()["sites"], "use a new lab or remove previous synthetic sites first"
static=provision("static")
file(static,"upload","index.html",b"public test marker","yes")
site("static.example.test",b"public test marker")
assert file(static,"read","index.html")["text"]=="public test marker"
# Synthetic artifacts in a public root must never be served by Nginx.
for artifact in ("fixture.key", "test.sqlite", "wp-config.php.save", "index.html~"):
    file(static,"upload",artifact,b"fixture", "yes")
    code=subprocess.check_output(["curl","-sS","-o","/dev/null","-w","%{http_code}",
        "-H","Host: static.example.test","http://127.0.0.1/"+artifact])
    assert code==b"403",(artifact,code)
    file(static,"remove",artifact,{})
print("PASS generated Nginx private file rules",flush=True)
file(static,"mkdir","docs",{})
file(static,"upload","docs/guide.txt",b"guide","yes")
assert file(static,"list","docs")["items"][0]["name"]=="guide.txt"
file(static,"remove","docs/guide.txt",{})
file(static,"remove","docs",{})
reject(lambda:file(static,"read","../state.json"))
folder=Path("/srv/maxpanel")/static/"public"
link=folder/"outside"
link.unlink(missing_ok=True)
link.symlink_to("/etc/hostname")
reject(lambda:file(static,"read","outside"))
link.unlink()
buf=io.BytesIO()
with zipfile.ZipFile(buf,"w") as z: z.writestr("sub/index.html","extracted")
file(static,"upload","upload.zip",buf.getvalue(),"yes")
file(static,"extract","upload.zip",{},"yes")
assert file(static,"read","sub/index.html")["text"]=="extracted"
job("domains",id=static,aliases=["alias.example.test"])
site("alias.example.test",b"public test marker")
job("pause",id=static)
time.sleep(.5)
assert subprocess.check_output(["curl","-s","-o","/dev/null","-w","%{http_code}","-H","Host: static.example.test","http://127.0.0.1/"])==b"503"
job("resume",id=static)
site("static.example.test",b"public test marker")
print("PASS static hosting, aliases, pause, file operations, isolation and ZIP",flush=True)

php=provision("php",database=True)
creds=api("hosting/credentials?id="+php,{})
assert creds["user"]==php
def sql(query):
    return subprocess.check_output([shutil.which("mariadb") or "mysql","--no-defaults","-u"+php,"-N",php,"-e",query],env=dict(os.environ,MYSQL_PWD=creds["password"]))
sql("CREATE TABLE IF NOT EXISTS sample (n int);DELETE FROM sample; INSERT INTO sample VALUES (123);")
file(php,"upload","index.php",b"<?php echo 'PHP '.PHP_MAJOR_VERSION;","yes")
site("php.example.test",b"PHP 8")
assert b"sample" in api("hosting/export?id="+php,raw=True)
job("backup",id=php)
backup=api("hosting/details?id="+php)["backups"][0]
assert b"files.tar.gz" in api("hosting/archive?id="+php+"&backup="+backup,raw=True)
sql("UPDATE sample SET n=42")
file(php,"upload","index.php",b"<?php echo 'changed';","yes")
job("restore",id=php,backup=backup,confirm="php.example.test")
assert sql("SELECT n FROM sample").strip()==b"123"
site("php.example.test",b"PHP 8")
job("rotate",id=php)
creds=api("hosting/credentials?id="+php,{})
assert sql("SELECT n FROM sample").strip()==b"123"
print("PASS native PHP and database recovery",flush=True)
api("hosting/import?id="+php+"&confirm=php.example.test",b"UPDATE sample SET n=789;")
assert sql("SELECT n FROM sample").strip()==b"789"
reject(lambda:api("hosting/import?id="+php+"&confirm=php.example.test",
    b"UPDATE sample SET n=42;INSERT INTO nonexistent_test_table VALUES (1);"))
assert sql("SELECT n FROM sample").strip()==b"789"
print("PASS restricted SQL import and rollback of changed data",flush=True)
with capacity.measure("node-install"):
    node=provision("node",runtime=os.getenv("MP_NODE_VERSION","22"))
site("node.example.test",b"node.example.test")
file(node,"upload","package.json",b'{"name":"demo","private":true}',"yes")
job("dependencies",id=node)
site("node.example.test",b"node.example.test")
job("runtime",id=node,entry="server.js",runtime="system")
site("node.example.test",b"node.example.test")
with capacity.measure("python-install"):
    python=provision("python")
site("python.example.test",b"python.example.test")
file(python,"upload","requirements.txt",b"# no dependencies\n","yes")
job("dependencies",id=python)
site("python.example.test",b"python.example.test")
proxy=provision("proxy",port=17001)
site("proxy.example.test",b"proxy response")
print("PASS native app services and reverse proxy",flush=True)
with capacity.measure("wp-install"):
    wp=provision("wordpress",runtime=os.getenv("MP_WORDPRESS_PHP",""),email="admin@example.test",title="MaxPanel integration",admin="testowner",password=secrets.token_hex(20))
site("wordpress.example.test",b"MaxPanel integration")
if os.getenv("MP_WORDPRESS_PHP"):
    file(wp,"upload","version.php",b"<?php echo PHP_VERSION;","yes")
    assert subprocess.check_output(["curl","-fsS","-H","Host: wordpress.example.test","http://127.0.0.1/version.php"]).startswith(os.environ["MP_WORDPRESS_PHP"].encode()+b".")
    file(wp,"remove","version.php",{})
root=Path("/srv/maxpanel")/wp/"public"
uploads=root/"wp-content"
def check_upload(name):
    file(wp,"upload","wp-content/"+name,b"wordpress upload","yes")
    assert subprocess.check_output(["curl","-fsS","-H","Host: wordpress.example.test","http://127.0.0.1/wp-content/"+name])==b"wordpress upload"
check_upload("initial.txt")
# Model a legacy site where chmod removed group inheritance.
uploads.chmod(0o750)
file(wp,"upload","wp-content/legacy.txt",b"legacy file","yes")
assert (uploads/"legacy.txt").group()==wp
job("repair",id=wp)
assert (uploads/"legacy.txt").group()=="www-data"
assert ((root/"wp-config.php").stat().st_mode & 0o077)==0
check_upload("repaired.txt")
job("backup",id=wp)
snapshot=api("hosting/details?id="+wp)["backups"][0]
file(wp,"remove","wp-content/repaired.txt",{})
job("restore",id=wp,backup=snapshot,confirm="wordpress.example.test")
assert file(wp,"read","wp-content/repaired.txt")["text"]=="wordpress upload"
# Wait for the graceful Nginx reload to retire the maintenance response.
site("wordpress.example.test",b"MaxPanel integration")
check_upload("restored.txt")
print("PASS WordPress installation, nested uploads, legacy permissions repair and restore",flush=True)
# Exercise every virtual host while all six remain provisioned.
for domain,expected in [("static",b"public test marker"),("php",b"PHP 8"),("node",b"node.example.test"),
                        ("python",b"python.example.test"),("proxy",b"proxy response"),
                        ("wordpress",b"MaxPanel integration")]:
    site(domain+".example.test",expected)
print("PASS responses from all six sites on one host",flush=True)
if capacity.ENABLED:
    capacity.database_cycle(php, sql)
if os.getenv("MP_WORKLOAD_SECONDS"):
    import workload
    workload.exercise(int(os.environ["MP_WORKLOAD_SECONDS"]), wp, root, sql)
if os.getenv("MP_LOAD_SECONDS"):
    import load_sites
    with capacity.measure("mixed-load"):
        load_sites.exercise(int(os.environ["MP_LOAD_SECONDS"]))
if not Path("/tmp/mp-pebble/ca.pem").exists():
    job("ssl",id=static,email="admin@example.test")
    site("static.example.test",b"public test marker",True)
    job("domains",id=static,aliases=["new.example.test"])
    site("new.example.test",b"public test marker",True)
    try:
        job("domains",id=static,aliases=["rejected.example.test"])
    except AssertionError as error:
        assert "Simulated validation failure" in str(error),error
    else:
        raise AssertionError("expected validation failure")
    site("new.example.test",b"public test marker",True)
    vhost=Path("/etc/nginx/conf.d")/("maxpanel-"+static+".conf")
    assert "rejected.example.test" not in vhost.read_text()
    assert "new.example.test" in vhost.read_text()
    blocked = subprocess.check_output(["curl", "-sS", "--cacert", "/tmp/tls/cert.pem",
        "-o", "/dev/null", "-w", "%{http_code}", "-H", "Host: unused.example.test", "https://127.0.0.1/"])
    assert blocked == b"404",blocked
    print("PASS unassigned hostname rejected by default HTTPS vhost",flush=True)
    print("PASS HTTP challenge routing, HTTPS alias change and failed issuance rollback with synthetic ACME",flush=True)
for s in api()["sites"]:
    if s["domain"].endswith(".example.test"): job("delete",id=s["id"],confirm=s["domain"])
print("PASS removal",flush=True)
