"""Field errors and interrupted certificate setup in the disposable hosting fixture."""
from pathlib import Path
from lab_api import api, job, site

assert not api()["sites"]
assert not Path("/tmp/mp-pebble/ca.pem").exists()
operations = set()


def failure(action, **options):
    try:
        job(action, **options)
    except AssertionError as err:
        result, = err.args
        assert result["error"] and not result["running"]
        assert result["operation"] not in operations
        operations.add(result["operation"])
        return result
    raise AssertionError("Expected the operation to fail")


domain = "shop.example.test"
error = failure("create", kind="php", domain=domain, aliases=["mxpanel"])
assert error["field"] == "aliases" and error["index"] == 0
error = failure("create", kind="php", domain=domain, runtime="8.99")
assert error["field"] == "runtime"
assert not api()["sites"]
sid = job("create", kind="php", domain=domain)
error = failure("domains", id=sid, aliases=["ok.example.test", domain.upper()])
assert error["field"] == "aliases" and error["index"] == 1
error = failure("create", kind="static", domain=domain)
assert error["field"] == "domain" and "index" not in error
assert api()["sites"][0]["aliases"] == []
print("PASS PHP subdomain, first and second extra domains, duplicate owner and unavailable PHP release")

# The test service rejects this name after the new HTTP site has been committed.
other = "retry.example.test"
error = failure("create", kind="static", domain=other, aliases=["rejected.example.test"],
                tls=True, email="admin@example.test")
assert "Simulated validation failure" in error["error"]
retry = error["id"]
assert retry != sid
assert not api("hosting/details?id="+retry)["site"]["tls"]
site(other, b"This site is ready")
job("domains", id=retry, aliases=[])
job("ssl", id=retry, email="admin@example.test")
site(other, b"This site is ready", True)
assert len(api()["sites"]) == 2
job("delete", id=retry, confirm=other)
job("delete", id=sid, confirm=domain)
print("PASS website retained after certificate failure, retry on same site and HTTPS response")
