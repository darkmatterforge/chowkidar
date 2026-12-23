#!/usr/bin/env bash
# The end-to-end tests: a fresh Chowkidar with a few containers, worked like a person
# would. Needs Docker, and `npm ci` done in ui/. Arguments go to Playwright.
#   ./test.sh                      builds the image and tests it
#   IMAGE=chowkidar:ci ./test.sh   tests an image that is there already
set -euo pipefail
cd "$(dirname "$0")"

port=18082
image=${IMAGE:-}
if [[ -z $image ]]; then
  image=chowkidar:test
  TAG=$image ./build.sh
fi

clean() { docker rm -f chowkidar-test e2e-good e2e-sick >/dev/null 2>&1 || true; }
trap clean EXIT
clean

health=(--health-interval=2s --health-timeout=2s --health-retries=1)
docker run -d --name e2e-good "${health[@]}" --health-cmd true busybox sleep 9999 >/dev/null
# unhealthy the first time it runs, healthy after a restart
docker run -d --name e2e-sick "${health[@]}" --health-cmd 'test -e /tmp/fixed' busybox \
  sh -c '[ -e /tmp/seen ] && touch /tmp/fixed; touch /tmp/seen; sleep 9999' >/dev/null
docker run -d --name chowkidar-test -p "$port:8080" -v /var/run/docker.sock:/var/run/docker.sock "$image" >/dev/null

for _ in {1..40}; do
  curl -fsS "http://localhost:$port/api/health" >/dev/null 2>&1 && break
  sleep 1
done || true
curl -fsS "http://localhost:$port/api/health" >/dev/null || { docker logs chowkidar-test; exit 1; }

cd ui
BASE_URL="http://localhost:$port" npx playwright test "$@" || { docker logs chowkidar-test | tail -50; exit 1; }
