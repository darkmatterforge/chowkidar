#!/usr/bin/env bash
# Every check a change must pass, the same here and in CI.
set -euo pipefail
cd "$(dirname "$0")"

new=(./cmd/chowkidar/... ./internal/{docker,legacy,maintenance,rules,secret,send,settings,store,tell,watch}/...)

echo "Formatting"
files=$(gofmt -l "${new[@]//\/.../}")
[[ -z $files ]] || { echo "Run gofmt -w on: $files"; exit 1; }

echo "Vet"
go vet "${new[@]}"
go vet -tags docker ./internal/docker

echo "Linter"
go run honnef.co/go/tools/cmd/staticcheck@latest "${new[@]}"

echo "Tests"
go test -race "${new[@]}"
