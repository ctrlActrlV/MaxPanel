#!/usr/bin/env bash
# Run in a disposable container. Provide the path to a verified Debian cloud image.
set -euo pipefail
base=$(realpath "$1")
cd "$(mktemp -d /tmp/mpguest.XXXXXXXX)"
case "${MP_VM_ARCH:-amd64}" in
  amd64) emulator=(qemu-system-x86_64 -machine q35 -cpu max) ;;
  arm64) emulator=(qemu-system-aarch64 -machine virt -cpu cortex-a72
                   -bios /usr/share/qemu-efi-aarch64/QEMU_EFI.fd) ;;
  *) echo "Use amd64 or arm64 for MP_VM_ARCH" >&2; exit 2 ;;
esac
mkdir seed
printf '%s\n' "${MP_VM_ARCH:-amd64}" >seed/architecture
cp /tests/guest.sh seed/user-data
case "${MP_GUEST_ACME:-0}" in
  0) ;;
  1|calendar)
    cp /tests/guest_acme.py seed/
    if [[ $MP_GUEST_ACME == calendar ]]; then touch seed/calendar; fi ;;
  *) echo "Use 0, 1 or calendar for MP_GUEST_ACME" >&2; exit 2 ;;
esac
if [[ ${MP_GUEST_ACCESS:-0} == 1 ]]; then cp /tests/guest_access.py seed/; fi
if [[ ${MP_GUEST_DATABASE:-0} == 1 ]]; then touch seed/cold-db; fi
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
cp "${2:-/release}"/maxpanel-*.run seed/mp.run
shopt -s nullglob
previous=("${3:-/tests/prior}"/maxpanel-v*.run)
if (( ${#previous[@]} )); then
  [[ ${#previous[@]} == 1 && ${previous[0]} =~ /maxpanel-(v[0-9]+\.[0-9]+\.[0-9]+)\.run$ ]]
  printf '%s\n' "${BASH_REMATCH[1]}" >seed/prior.version
  cp "${previous[0]}" seed/prior.run
fi
genisoimage -quiet -output seed.iso -volid cidata -joliet -rock seed
status=0
timeout 1800 "${emulator[@]}" -accel tcg,thread=single -m 512 -smp 1 -nic user,model=virtio-net-pci,restrict=on \
  -global virtio-net-pci.romfile= -display none -monitor none -serial file:serial.log -no-reboot \
  -drive file="$base",format=qcow2,if=virtio,snapshot=on \
  -drive file=seed.iso,format=raw,if=virtio,readonly=on || status=$?
grep -aE 'MPGUEST|MemTotal:|MemAvailable:|SwapTotal:|Memory(Max|Current)=|MainPID=' serial.log || true
if (( status )); then exit "$status"; fi
grep -aq "MPGUEST architecture ${MP_VM_ARCH:-amd64} " serial.log
grep -aq 'MPGUEST PASS' serial.log
grep -aq 'MPGUEST exit=0' serial.log
