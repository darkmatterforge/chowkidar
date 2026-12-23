#!/usr/bin/env bash
# Runs Chowkidar from the source, with pages that change as you save them.
# Its settings go to ./config, and the pages are at http://localhost:5173.
set -euo pipefail
cd "$(dirname "$0")"

[[ -d ui/node_modules ]] || (cd ui && npm ci)
trap 'kill 0' EXIT
APP_PATH=${APP_PATH:-$PWD/config} go run ./cmd/chowkidar &
(cd ui && npm run dev) &
wait -n
