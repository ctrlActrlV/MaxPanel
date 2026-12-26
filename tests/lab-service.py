#!/usr/bin/python3
"""Lifecycle stand-in for the Debian Docker suite only. Runs native site binaries."""
import os
import pathlib
import pwd
import signal
import subprocess
import sys
import time

if not (pathlib.Path("/.dockerenv").exists() and pathlib.Path("/tmp/test-maxpanel").exists()):
    raise SystemExit(2)
os.umask(0o022)
args = sys.argv[1:]
unit = args[-1]
action = args[0]
def background(cmd, **kwargs):
    with open("/tmp/test-services.log", "ab") as log:
        return subprocess.Popen(cmd, stdout=log, stderr=log, stdin=subprocess.DEVNULL,
                                start_new_session=True, **kwargs)

if sys.argv[0].endswith("systemd-run"):
    cmd = args[args.index("--")+1:]
    uid = next((v.split("=")[1] for v in args if v.startswith("--uid=")), None)
    if uid:
        folder = next(v.split("=")[1] for v in args if v.startswith("--working-directory="))
        info = pwd.getpwnam(uid)
        sys.exit(subprocess.call(cmd,user=uid,group=info.pw_gid,extra_groups=[],cwd=folder,
                                 env=dict(v.split("=",1)[1].split("=",1) for v in args if v.startswith("--setenv="))))
    if cmd[0] == "/usr/bin/apt-get" and os.getenv("MP_COLD") == "1":
        os.execv(cmd[0], cmd)
    if cmd[0] == "/usr/bin/certbot" and pathlib.Path("/tmp/mp-pebble/ca.pem").exists():
        # Route only to the isolated CA, even if Certbot has no account yet.
        os.environ["REQUESTS_CA_BUNDLE"]="/tmp/mp-pebble/ca.pem"
        os.execv(cmd[0],cmd+["--server","https://127.0.0.1:14000/dir"])
    if cmd[0] == "/usr/bin/certbot":
        if cmd[1]=="delete": sys.exit(0)
        import shutil
        # Check the actual HTTP-01 route for every requested name, including
        # names added after the first certificate was issued.
        webroot = pathlib.Path(cmd[cmd.index("-w")+1]) / ".well-known/acme-challenge"
        webroot.mkdir(parents=True, exist_ok=True)
        marker = webroot / "maxpanel-test"
        marker.write_text("verified challenge")
        try:
            for i, value in enumerate(cmd):
                if value != "-d":
                    continue
                for _ in range(30):
                    response = subprocess.run(["curl", "-fsS", "-H", "Host: "+cmd[i+1],
                        "http://127.0.0.1/.well-known/acme-challenge/maxpanel-test"], capture_output=True)
                    if response.stdout == b"verified challenge":
                        break
                    time.sleep(.1)
                else:
                    raise SystemExit("Challenge unreachable for "+cmd[i+1])
                if cmd[i+1] == "rejected.example.test":
                    raise SystemExit("Simulated validation failure")
        finally:
            marker.unlink()
        target=pathlib.Path("/etc/letsencrypt/live")/cmd[cmd.index("--cert-name")+1]
        target.mkdir(parents=True,exist_ok=True)
        shutil.copy("/tmp/tls/cert.pem",target/"fullchain.pem")
        shutil.copy("/tmp/tls/key.pem",target/"privkey.pem")
        sys.exit(0)
    raise SystemExit("Test image missing a prerequisite: "+str(cmd))

if unit=="nginx":
    pid = pathlib.Path("/run/nginx.pid")
    if not pid.exists() or not pid.read_text().strip(): subprocess.check_call(["nginx"])
    elif action=="reload": subprocess.check_call(["nginx","-s","reload"])
elif unit.startswith("php8.") and unit.endswith("-fpm"):
    fail=pathlib.Path("/tmp/mp-fail-"+unit)
    if fail.is_file():
        fail.unlink()
        raise SystemExit("simulated reload failure for "+unit)
    pid=pathlib.Path("/run/php/"+unit+".pid")
    if pid.exists(): os.kill(int(pid.read_text()),signal.SIGUSR2)
    else: subprocess.check_call(["php-fpm"+unit[3:-4],"-g",str(pid),"-D"])
elif unit == "mariadb" and os.getenv("MP_COLD") == "1":
    def ready():
        return subprocess.run(["mariadb", "-Nse", "SELECT 1"], capture_output=True).returncode == 0
    if not ready():
        account = pwd.getpwnam("mysql")
        os.chown("/run/mysqld", account.pw_uid, account.pw_gid)
        server = background(["mariadbd", "--user=mysql", "--skip-networking"])
        for _ in range(150):
            if ready():
                break
            if server.poll() is not None:
                raise RuntimeError("MariaDB exited during startup")
            time.sleep(.2)
        else:
            raise TimeoutError("MariaDB")
elif unit=="redis-server":
    if not pathlib.Path("/run/redis/redis-server.pid").exists():
        os.makedirs("/run/redis",exist_ok=True)
        subprocess.check_call(["redis-server","--bind","127.0.0.1","--daemonize","yes",
            "--pidfile","/run/redis/redis-server.pid","--dir","/tmp"])
elif unit.startswith("maxpanel-mp") and action in ("restart","disable","stop"):
    pid=pathlib.Path("/tmp/"+unit+".pid")
    if pid.exists():
        try: os.killpg(int(pid.read_text()),signal.SIGTERM)
        except ProcessLookupError: pass
        pid.unlink()
        time.sleep(.4)
    if action=="restart":
        opts=dict(line.split("=",1) for line in pathlib.Path("/etc/systemd/system/"+unit).read_text().splitlines() if "=" in line)
        account=pwd.getpwnam(opts["User"])
        env=dict(pair.split("=",1) for pair in opts["Environment"].split())
        env["HOME"]=opts["WorkingDirectory"]
        proc=background(opts["ExecStart"].split(),cwd=opts["WorkingDirectory"],user=account.pw_uid,
                        group=account.pw_gid,extra_groups=[],env=env)
        pid.write_text(str(proc.pid))
