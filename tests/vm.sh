#!/usr/bin/env bash
# Run in a disposable container. Provide the path to a verified Debian cloud image.
set -euo pipefail
base=$(realpath "$1")
cd /tmp
mkdir -p seed
cp /tests/guest.sh seed/user-data
mkdir -p seed/pkgs
cp /tmp/pkgs/*.deb seed/pkgs/
(
  cd seed/pkgs
  for f in *.deb; do
    dpkg-deb -f "$f"
    printf 'Filename: ./%s\nSize: %s\nSHA256: %s\n\n' "$f" "$(stat -c %s "$f")" "$(sha256sum "$f" | cut -d' ' -f1)"
  done > Packages
)
printf 'instance-id: mp-vm\nlocal-hostname: maxpanel-test\n' >seed/meta-data
cp /release/maxpanel-*.run seed/mp.run
if [[ -f /tests/prior/maxpanel-v0.3.1.run ]]; then cp /tests/prior/maxpanel-v0.3.1.run seed/prior.run; fi
genisoimage -quiet -output seed.iso -volid cidata -joliet -rock seed
timeout 1800 qemu-system-x86_64 -accel tcg,thread=single -cpu max -m 512 -smp 1 -nic user,model=virtio-net-pci,restrict=on \
  -display none -monitor none -serial file:/tmp/serial.log -no-reboot \
  -drive file="$base",format=qcow2,if=virtio,snapshot=on \
  -drive file=seed.iso,format=raw,if=virtio,readonly=on || true
grep -aE 'MPGUEST|MemTotal:|MemAvailable:|SwapTotal:|Memory(Max|Current)=|MainPID=' /tmp/serial.log || true
grep -aq 'MPGUEST PASS' /tmp/serial.log
grep -aq 'MPGUEST exit=0' /tmp/serial.log
