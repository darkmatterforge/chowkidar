#!/usr/bin/env bash
# Tries the image inside a real Kubernetes cluster, the one kubectl points at.
#   IMAGE=chowkidar:ci ./test-cluster.sh    the nodes must have that image already
set -euo pipefail
cd "$(dirname "$0")"

image=${IMAGE:-chowkidar:local} port=18080
go test -tags kube -count=1 -timeout 20m -v ./internal/kube -run RealCluster

kubectl apply -f deploy/kubernetes/act.yaml
sed "s|darkmatterforge/chowkidar:latest|$image|" deploy/kubernetes/chowkidar.yaml | kubectl apply -f -
kubectl -n chowkidar rollout status deployment/chowkidar --timeout=3m || { kubectl -n chowkidar describe pods; exit 1; }
kubectl -n chowkidar port-forward service/chowkidar "$port:8080" >/dev/null &
trap 'kill %1' EXIT

jar=$(mktemp) password=$(head -c 18 /dev/urandom | base64)
ask() { curl -fsS -b "$jar" -c "$jar" --retry 10 --retry-connrefused --retry-delay 1 -H 'Content-Type: application/json' "$@"; }
ask "http://localhost:$port/api/health" >/dev/null
ask -d "{\"user\":\"test\",\"password\":\"$password\"}" "http://localhost:$port/api/sign-in" >/dev/null
for _ in {1..30}; do
  apps=$(ask "http://localhost:$port/api/apps")
  if grep -q '"name":"kube-system/coredns"' <<<"$apps" && grep -q '"kind":"kubernetes"' <<<"$apps"; then
    echo "It found the cluster it runs in"
    exit 0
  fi
  sleep 2
done
echo "It didn't find its own cluster: $apps"
kubectl -n chowkidar logs deployment/chowkidar
exit 1
