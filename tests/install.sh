#!/usr/bin/env bash
# Mount only release files and synthetic fixtures. Never mount host system directories.
set -euo pipefail
for image in golang:1.26-bookworm ubuntu:24.04; do
  docker run --rm --network none --cpus 1 --memory 512m --memory-swap 512m --pids-limit 80 \
    -v "$PWD/dist:/release:ro" -v "$PWD/scripts/install-command.sh:/generator.sh:ro" -v "$PWD/tests:/tests:ro" "$image" bash /tests/lifecycle.sh
done
