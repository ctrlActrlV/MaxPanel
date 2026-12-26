"""Install real distribution packages through the panel in the capped lab."""
import os
import subprocess
import capacity
from lab_api import api, job

assert capacity.ENABLED and os.environ["MP_COLD"] == "1"
for module in ("nginx", "php", "database", "node", "python", "certbot"):
    assert not api()["modules"][module], module
    with capacity.measure("install-" + module):
        job("install", module=module)
        assert api()["modules"][module], module
    if module == "database":
        settings = subprocess.check_output(["mariadb", "-Nse",
            "SELECT @@innodb_buffer_pool_size,@@key_buffer_size,@@max_connections,@@performance_schema"])
        assert settings.split() == [b"33554432", b"4194304", b"20", b"0"], settings
        print("PASS MariaDB running with MaxPanel defaults", flush=True)
print("PASS six cold module installs", flush=True)
