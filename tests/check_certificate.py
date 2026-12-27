"""Record or compare the HTTPS leaf served for one hostname you administer."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import socket
import ssl
import sys


def observe(host):
    context = ssl.create_default_context()
    with socket.create_connection((host, 443), timeout=10) as raw:
        with context.wrap_socket(raw, server_hostname=host) as tls:
            leaf = tls.getpeercert()
            return {
                "hostname": host,
                "sha256": hashlib.sha256(tls.getpeercert(binary_form=True)).hexdigest(),
                "expires": leaf["notAfter"],
            }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("hostname", help="one ASCII website hostname, without a scheme or port")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--record", type=Path, help="create a new baseline JSON file")
    mode.add_argument("--compare", type=Path, help="compare against a saved baseline")
    args = parser.parse_args()
    host = args.hostname.lower()
    labels = host.split(".")
    if (len(host) > 253 or len(labels) < 2 or labels[-1].isdigit()
            or not all(re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", name) for name in labels)):
        parser.error("Enter one full website hostname, for example shop.example.com.")

    if args.compare:
        before = json.loads(args.compare.read_text(encoding="utf-8"))
        if not isinstance(before, dict) or before.get("hostname") != host:
            parser.error("The baseline is for a different hostname.")
        if not re.fullmatch(r"[a-f0-9]{64}", str(before.get("sha256", ""))):
            parser.error("The baseline is missing a valid fingerprint.")
        expiry = ssl.cert_time_to_seconds(str(before.get("expires", "")))

    current = observe(host)
    print(json.dumps(current, indent=2))
    if args.record:
        with args.record.open("x", encoding="utf-8") as out:
            json.dump(current, out)
            out.write("\n")
        print("Saved verified HTTPS baseline.")
        return 0
    if before["sha256"] == current["sha256"]:
        print("The same certificate is still served. Check again after the next renewal.")
        return 2
    if ssl.cert_time_to_seconds(current["expires"]) <= expiry:
        print("The certificate changed without a later expiry. Check the deployment.")
        return 1
    print("A different trusted certificate with a later expiry is now served.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError) as error:
        sys.exit("Certificate check failed. " + str(error))
