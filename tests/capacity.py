"""Opt-in cgroup v2 sampling and synthetic SQL checks for tests/hosting.py only."""
from contextlib import contextmanager
import os
from pathlib import Path
import threading
import time

CG = Path("/sys/fs/cgroup")
ENABLED = os.getenv("MP_CAPACITY") == "1"


def counters(name):
    return {key: int(value) for key, value in
            (line.split() for line in (CG / name).read_text().splitlines())}


@contextmanager
def measure(phase):
    if not ENABLED:
        yield
        return
    assert Path("/.dockerenv").exists() and Path("/tmp/test-maxpanel").exists()
    assert (CG / "memory.max").read_text().strip() == str(512 << 20)
    assert (CG / "memory.swap.max").read_text().strip() == "0"
    pid = int(Path("/tmp/panel.pid").read_text())
    status = Path(f"/proc/{pid}/status")
    before = counters("memory.events")
    start = time.monotonic()
    stop = threading.Event()
    peak = [0, 0, 0]
    errors = []

    def sample():
        try:
            while True:
                total = int((CG / "memory.current").read_text())
                anon = counters("memory.stat")["anon"]
                rss = next(int(line.split()[1]) * 1024 for line in status.read_text().splitlines()
                           if line.startswith("VmRSS:"))
                peak[:] = map(max, peak, (total, anon, rss))
                if stop.wait(0.1):
                    break
        except Exception as exc:
            errors.append(exc)

    thread = threading.Thread(target=sample)
    thread.start()
    try:
        yield
    finally:
        stop.set()
        thread.join()
        after = counters("memory.events")
        print(f"MEM {phase} seconds={time.monotonic()-start:.1f} "
              f"totalMiB={peak[0]/2**20:.1f} anonMiB={peak[1]/2**20:.1f} "
              f"panelRSSMiB={peak[2]/2**20:.1f} oom={after['oom']-before['oom']} "
              f"kills={after['oom_kill']-before['oom_kill']}", flush=True)
    if errors:
        raise errors[0]
    assert peak[2] > 0 and after["oom"] == before["oom"] and after["oom_kill"] == before["oom_kill"]


def database_cycle(php, sql):
    from lab_api import api, file, job
    # 8192 rows of 1 KiB, in batches below the server's packet limit.
    rows = b",".join([b"('" + b"x"*1024 + b"')"] * 128)
    body = (b"CREATE TABLE capacity_test (v VARBINARY(1024));\n" +
            (b"INSERT INTO capacity_test VALUES " + rows + b";\n") * 64)
    query = "SELECT COUNT(*),SUM(OCTET_LENGTH(v)) FROM capacity_test"
    with measure("sql-import"):
        api("hosting/import?id="+php+"&confirm=php.example.test", body)
        assert sql(query).split() == [b"8192", b"8388608"]
    del body
    before = set(api("hosting/details?id="+php)["backups"])
    with measure("site-backup"):
        job("backup", id=php)
    snapshot, = set(api("hosting/details?id="+php)["backups"]) - before
    sql("DELETE FROM capacity_test")
    file(php, "upload", "index.php", b"changed", "yes")
    with measure("site-restore"):
        job("restore", id=php, backup=snapshot, confirm="php.example.test")
        assert sql(query).split() == [b"8192", b"8388608"]
        assert "PHP_MAJOR_VERSION" in file(php, "read", "index.php")["text"]
    print("PASS 8 MiB database payload and file restore with all sites present", flush=True)
