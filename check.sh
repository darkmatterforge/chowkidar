#!/usr/bin/env bash
# Every check a change must pass, the same here and in CI.
set -euo pipefail
cd "$(dirname "$0")"

echo "Formatting"
files=$(gofmt -l cmd internal ui/embed.go)
[[ -z $files ]] || { echo "Run gofmt -w on: $files"; exit 1; }
long=$(git ls-files '*.go' | grep -v _test.go | xargs awk 'length > 160 { print FILENAME ":" FNR }')
[[ -z $long ]] || { echo "Break these long lines: $long"; exit 1; }

echo "Vet"
go vet ./...
go vet -tags docker ./internal/docker ./internal/probe
go vet -tags kube ./internal/kube

echo "Linter"
go run honnef.co/go/tools/cmd/staticcheck@latest ./...

echo "Tests"
go test -race ./...

echo "Pages"
cd ui
[[ -d node_modules ]] || npm ci
npm run check
