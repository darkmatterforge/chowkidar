#!/usr/bin/env bash
# Builds the image, always from the newest base images.
#   ./build.sh                          chowkidar:local for this machine
#   TAG=me/chowkidar:1.0 VERSION=1.0 ./build.sh
set -euo pipefail
cd "$(dirname "$0")"

version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
docker build --pull --build-arg "APP_VERSION=$version" -t "${TAG:-chowkidar:local}" .
