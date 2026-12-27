"""Management recovery rehearsal. Only run via vm.sh in a private QEMU guest."""
from pathlib import Path
import ssl
import socket
import subprocess
import time


def run(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE, timeout=120).stdout


def exercise():
    seed = Path("/mnt/seed")
    if (run("systemd-detect-virt", "--vm").strip() != "qemu"
            or not (seed/"guest_access.py").is_file()
            or not (seed/"meta-data").read_text().startswith("instance-id: mp-vm")
            or "Status: inactive" not in run("ufw", "status")):
        raise RuntimeError("Access checks require a disposable QEMU guest with inactive UFW")
    # A separate client network reproduces an address change without a public listener.
    peer = ("ip", "netns", "exec", "mp-client")
    host, first, second = "192.0.2.1", "192.0.2.2", "192.0.2.3"
    print("MPGUEST preparing isolated client network", flush=True)
    run("ip", "netns", "add", "mp-client")
    run("ip", "link", "add", "mp-host", "type", "veth", "peer", "name", "mp-admin")
    run("ip", "link", "set", "mp-admin", "netns", "mp-client")
    run("ip", "addr", "add", host + "/24", "dev", "mp-host")
    run("ip", "link", "set", "mp-host", "up")
    run(*peer, "ip", "link", "set", "lo", "up")
    run(*peer, "ip", "link", "set", "mp-admin", "up")
    run(*peer, "ip", "addr", "add", first + "/24", "dev", "mp-admin")
    run("env", "MAXPANEL_BIND=" + host, "bash", str(seed/"mp.run"))
    run("systemctl", "start", "ssh.service")

    def permit(ip):
        run("ufw", "allow", "in", "on", "mp-host", "from", ip, "to", host,
            "port", "8443", "proto", "tcp")

    def direct(expected):
        # Return 2 only for a blocked TCP connection. TLS or application failures
        # must not count as a successful firewall check.
        code = subprocess.run([*peer, "python3", __file__, "probe", host], timeout=20).returncode
        assert code == (0 if expected else 2), (code, expected)

    # Replace the earlier guest-wide test allow with a single test address.
    run("ufw", "--force", "delete", "allow", "8443/tcp")
    permit(first)
    run("ufw", "--force", "enable")
    direct(True)
    run(*peer, "ip", "addr", "del", first + "/24", "dev", "mp-admin")
    run(*peer, "ip", "addr", "add", second + "/24", "dev", "mp-admin")
    direct(False)
    baseline = run("ufw", "status", "numbered")
    report = run("maxpanel-ctl", "doctor")
    assert "Local HTTPS and version verified" in report
    assert baseline == run("ufw", "status", "numbered")
    print("MPGUEST changed client IP denied, local check passed, rules unchanged PASS", flush=True)

    # Generate an ephemeral non-admin SSH identity only inside the guest.
    run("useradd", "-m", "-s", "/bin/sh", "mpvisitor")
    run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", "/run/mpvisitor")
    run("install", "-d", "-o", "mpvisitor", "-m", "700", "/home/mpvisitor/.ssh")
    run("install", "-o", "mpvisitor", "-m", "600", "/run/mpvisitor.pub",
        "/home/mpvisitor/.ssh/authorized_keys")
    known = Path("/run/mp-hosts")
    known.write_text(host + " " + Path("/etc/ssh/ssh_host_ed25519_key.pub").read_text())
    line = next(line for line in report.splitlines() if line.startswith("ssh -N "))
    args = line.split()[1:-1]
    assert args == ["-N", "-o", "ExitOnForwardFailure=yes", "-L",
                    "127.0.0.1:9443:" + host + ":8443", "-p", "22"]
    ssh = subprocess.Popen([*peer, "ssh", "-i", "/run/mpvisitor", "-o", "BatchMode=yes",
                            "-o", "StrictHostKeyChecking=yes", "-o", "UserKnownHostsFile=" + str(known),
                            *args, "mpvisitor@" + host])
    try:
        for _ in range(45):
            assert ssh.poll() is None
            if "127.0.0.1:9443" in run(*peer, "ss", "-lnt"):
                break
            time.sleep(1)
        run(*peer, "python3", __file__, "probe", "127.0.0.1")
        print("MPGUEST exact SSH tunnel reached address-bound HTTPS with changed IP PASS", flush=True)
    finally:
        ssh.terminate()
        ssh.wait(timeout=10)

    permit(second)
    direct(True)
    # The second firewall is in the client namespace. Exercise loss of both
    # routes and recover through cloud-init's independent console context.
    edge = [*peer, "iptables", "-w"]
    rule = ["OUTPUT", "-p", "tcp", "-d", host, "-j", "REJECT"]

    def ssh_check(expected):
        result = subprocess.run([*peer, "python3", __file__, "ssh", host], timeout=15)
        assert result.returncode == (0 if expected else 2)

    ssh_check(True)
    run(*edge, "-I", *rule)
    direct(False)
    ssh_check(False)
    run(*edge, "-D", *rule)
    ssh_check(True)
    direct(True)
    run("ufw", "--force", "disable")
    print("MPGUEST independent network filter blocked access, console-side recovery PASS", flush=True)


if __name__ == "__main__":
    import sys
    assert sys.argv[1] in {"probe", "ssh"} and sys.argv[2] in {"127.0.0.1", "192.0.2.1"}
    ip = sys.argv[2]
    port = 22 if sys.argv[1] == "ssh" else (9443 if ip == "127.0.0.1" else 8443)
    try:
        raw = socket.create_connection((ip, port), timeout=5)
    except (TimeoutError, ConnectionRefusedError):
        sys.exit(2)
    if port == 22:
        with raw:
            assert raw.recv(64).startswith(b"SSH-")
        sys.exit(0)
    tls = ssl.create_default_context(cafile="/etc/maxpanel/tls/cert.pem")
    with raw, tls.wrap_socket(raw, server_hostname="127.0.0.1") as stream:
        stream.sendall(b"GET /api/status HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: close\r\n\r\n")
        assert stream.makefile("rb").readline().split()[1] == b"200"
