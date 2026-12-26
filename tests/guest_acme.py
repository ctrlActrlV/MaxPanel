"""Run only from guest.sh, in a disposable offline VM after Nginx setup."""
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import time


def exercise(job):
    assert Path("/mnt/seed/meta-data").read_text().startswith("instance-id: mp-vm")
    assert not Path("/etc/letsencrypt/live").exists()
    directory = Path("/run/mp-acme")
    directory.mkdir(mode=0o700)
    host = "ssl.example.test"
    endpoint = "https://127.0.0.1:14000/dir"

    def run(*args):
        subprocess.run(args, check=True, stdout=subprocess.DEVNULL, timeout=220,
                       env={**os.environ, "DEBIAN_FRONTEND": "noninteractive"})

    run("apt-get", "install", "-y", "--no-install-recommends", "pebble", "openssl")
    run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-days", "1", "-nodes",
        "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
        "-keyout", str(directory/"key.pem"), "-out", str(directory/"ca.pem"))
    config = {"listenAddress": "127.0.0.1:14000", "managementListenAddress": "127.0.0.1:15000",
              "certificate": "ca.pem", "privateKey": "key.pem", "httpPort": 80, "tlsPort": 443}
    (directory/"config.json").write_text(json.dumps({"pebble": config}))
    with Path("/etc/hosts").open("a") as hosts:
        hosts.write("\n127.0.0.1 " + host + "\n")
    with (directory/"pebble.log").open("wb") as log:
        pebble = subprocess.Popen(["pebble", "-config", "config.json"], cwd=directory,
                                  stdout=log, stderr=log, env={**os.environ, "PEBBLE_VA_NOSLEEP": "1",
                                  "PEBBLE_WFE_NONCEREJECT": "0", "PEBBLE_AUTHZREUSE": "0"})
    try:
        import urllib.request
        tls = ssl.create_default_context(cafile=str(directory/"ca.pem"))
        for _ in range(60):
            try:
                with urllib.request.urlopen("https://127.0.0.1:15000/roots/0", context=tls, timeout=3) as r:
                    trust = ssl.create_default_context(cadata=r.read().decode())
                break
            except OSError:
                assert pebble.poll() is None
                time.sleep(.5)
        else:
            raise TimeoutError("Pebble")

        def serial():
            with socket.create_connection(("127.0.0.1", 443), timeout=6) as raw:
                with trust.wrap_socket(raw, server_hostname=host) as connection:
                    return connection.getpeercert()["serialNumber"]

        job(dict(action="install", module="certbot"))
        run("systemctl", "is-enabled", "certbot.timer")
        run("systemctl", "is-active", "certbot.timer")
        run("systemctl", "set-environment", "REQUESTS_CA_BUNDLE=" + str(directory/"ca.pem"))
        ini = Path("/etc/letsencrypt/cli.ini")
        ini.parent.mkdir(exist_ok=True)
        ini.write_text("server = " + endpoint + "\n")
        sid = job(dict(action="create", kind="static", domain=host, tls=True, email="admin@example.test"))
        first = serial()
        print("MPGUEST private ACME issued and served PASS", flush=True)
        job(dict(action="pause", id=sid))
        renewal = Path("/etc/letsencrypt/renewal") / ("maxpanel-" + sid + ".conf")
        text = renewal.read_text()
        assert endpoint in text and "systemctl reload nginx" in text
        ini.write_text(ini.read_text() + "no-random-sleep-on-renew = true\n")
        run("systemctl", "start", "certbot.service")
        assert serial() == first
        print("MPGUEST unchanged before renewal window PASS", flush=True)
        # Make this private lineage due and bring the timer forward in this VM only.
        renewal.write_text("renew_before_expiry = 60000 days\n" + text)
        override = Path("/run/systemd/system/certbot.timer.d")
        override.mkdir()
        (override/"test.conf").write_text("[Timer]\nOnCalendar=\nOnActiveSec=4s\nRandomizedDelaySec=0\nAccuracySec=1s\n")
        run("systemctl", "daemon-reload")
        run("systemctl", "restart", "certbot.timer")
        for _ in range(180):
            time.sleep(1)
            if serial() != first:
                break
        else:
            raise TimeoutError("timer did not deploy a renewed certificate")
        run("systemctl", "is-active", "nginx")
        print("MPGUEST systemd timer renewed while paused and Nginx served new certificate PASS", flush=True)
        job(dict(action="delete", id=sid, confirm=host))
        assert not renewal.exists()
    finally:
        pebble.terminate()
        pebble.wait(timeout=15)
