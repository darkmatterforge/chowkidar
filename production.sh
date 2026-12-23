#!/usr/bin/env bash
# Starts or updates Chowkidar on this machine with docker compose, and waits until it
# is healthy.
#   ./production.sh          the published image
#   ./production.sh --build  this source instead
set -euo pipefail
cd "$(dirname "$0")"

if [[ ${1:-} == --build ]]; then
  ./build.sh
  export CHOWKIDAR_IMAGE=chowkidar:local
else
  docker compose pull chowkidar
fi
docker compose up -d --wait chowkidar
docker compose ps chowkidar
