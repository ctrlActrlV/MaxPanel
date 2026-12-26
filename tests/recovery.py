"""Restore failures must leave the pre-restore site usable in the Docker lab."""
import os
from pathlib import Path
import shutil
import subprocess
from lab_api import api, file, job, site

assert Path("/.dockerenv").is_file() and Path("/tmp/test-maxpanel").is_file()
assert not api()["sites"], "start with an empty synthetic lab"


def expect_failed_restore(sid, domain, snapshot):
    try:
        job("restore", id=sid, backup=snapshot, confirm=domain)
    except AssertionError as exc:
        assert isinstance(exc.args[0], dict) and exc.args[0].get("error")
    else:
        raise AssertionError("expected restore failure")


def check_cleanup(sid):
    home = Path("/srv/maxpanel") / sid
    assert not list(home.glob(".previous-*")) and not list(home.glob(".restore-*"))
    assert len(api("hosting/details?id="+sid)["backups"]) == 2


def php_restore():
    domain = "recovery-php.example.test"
    version = api()["php"][0]
    sid = job("create", kind="php", domain=domain, runtime=version, database=True)
    marker = Path("/tmp/mp-fail-php"+version+"-fpm")
    try:
        password = api("hosting/credentials?id="+sid, {})["password"]

        def sql(query):
            return subprocess.check_output(
                [shutil.which("mariadb") or "mysql", "--no-defaults", "-u"+sid, "-N", sid, "-e", query],
                env=dict(os.environ, MYSQL_PWD=password)).strip()

        sql("CREATE TABLE sample (n INT); INSERT INTO sample VALUES (1)")
        file(sid, "upload", "index.php", b"<?php echo 'snapshot';", "yes")
        job("backup", id=sid)
        snapshot, = api("hosting/details?id="+sid)["backups"]
        sql("UPDATE sample SET n=2")
        file(sid, "upload", "index.php", b"<?php echo 'working version';", "yes")
        marker.touch()
        expect_failed_restore(sid, domain, snapshot)
        assert not marker.exists(), "PHP reload failure was not exercised"
        assert sql("SELECT n FROM sample") == b"2", "database changed despite failed PHP restore"
        site(domain, b"working version")
        check_cleanup(sid)
        print("PASS failed PHP reload restored files and database and left no staging directories")
    finally:
        marker.unlink(missing_ok=True)
        job("delete", id=sid, confirm=domain)


def app_restore():
    domain = "recovery-node.example.test"
    sid = job("create", kind="node", domain=domain, runtime="system", entry="server.js")
    try:
        working = file(sid, "read", "server.js")["text"].encode()
        file(sid, "upload", "server.js", b"process.exit(1)", "yes")
        job("backup", id=sid)
        snapshot, = api("hosting/details?id="+sid)["backups"]
        file(sid, "upload", "server.js", working, "yes")
        job("restart", id=sid)
        site(domain, domain.encode())
        expect_failed_restore(sid, domain, snapshot)
        assert file(sid, "read", "server.js")["text"].encode() == working, "app files changed despite failed restart"
        site(domain, domain.encode())
        check_cleanup(sid)
        print("PASS failed Node startup restored previous files, restarted the app and cleaned staging")
    finally:
        job("delete", id=sid, confirm=domain)


if __name__ == "__main__":
    php_restore()
    app_restore()
