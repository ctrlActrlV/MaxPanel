"""Bounded loopback traffic for the six synthetic sites. No external targets."""
import concurrent.futures
import http.client
from pathlib import Path
import time

HOSTS = [("static", b"public test marker"), ("php", b"PHP 8"), ("node", b"node.example.test"),
         ("python", b"python.example.test"), ("proxy", b"proxy response"),
         ("wordpress", b"MaxPanel integration")]


def exercise(seconds, *, pages=(), maintenance=None):
    assert Path("/tmp/test-maxpanel").exists() and Path("/.dockerenv").exists()
    assert 1 <= seconds <= 900
    def events():
        return dict(line.split() for line in Path("/sys/fs/cgroup/memory.events").read_text().splitlines())
    before = events()
    start = time.monotonic()
    def client(index):
        timings = []
        for iteration in range(10*seconds):
            began = time.monotonic()
            if began >= start+seconds:
                break
            kind, token = HOSTS[(iteration+index*2) % len(HOSTS)]
            path = "/"
            if kind == "wordpress" and pages:
                path, token = pages[(iteration // len(HOSTS) + index) % len(pages)]
            conn = http.client.HTTPConnection("127.0.0.1", 80, timeout=10)
            try:
                conn.request("GET", path, headers={"Host":kind+".example.test"})
                response = conn.getresponse()
                assert response.status == 200 and token in response.read(), (kind, path, response.status)
            finally:
                conn.close()
            elapsed = time.monotonic()-began
            timings.append(elapsed)
            time.sleep(max(0,.1-elapsed))
        return timings
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        pending = pool.submit(maintenance, start, seconds) if maintenance else None
        times = sorted(t for client_times in pool.map(client,range(3)) for t in client_times)
        if pending:
            pending.result()
    assert len(times) >= 6 and events()["oom_kill"] == before["oom_kill"]
    print("PASS mixed HTTP",len(times),"responses in",round(time.monotonic()-start,1),
          "seconds, p95 ms",round(times[int(len(times)*.95)]*1000,1),"no OOM kills",flush=True)
