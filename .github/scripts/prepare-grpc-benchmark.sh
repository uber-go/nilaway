#!/usr/bin/env bash
set -euo pipefail

# This is a frozen benchmark input, not a dependency of NilAway.
export GOENV=off GOWORK=off GO111MODULE=on GOTOOLCHAIN=local
export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
export GOPRIVATE='' GONOPROXY=none GONOSUMDB=none
export GOFLAGS=-mod=readonly GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0

module=$(go mod download -json google.golang.org/grpc@v1.72.2)
dir=$(jq -er '
  select(.Sum == "h1:TdbGzwb82ty4OusHWepvFWGLgIbNo1/SUynEN0ssqv8=" and
         .GoModSum == "h1:wH5Aktxcg25y1I3w7H69nHfXdOG3UiadoBtjh3izSDM=")
  | .Dir | select(type == "string" and length > 0)
' <<< "$module") || {
  echo "Failed to verify the pinned gRPC benchmark module" >&2
  exit 1
}

(
  cd "$dir"
  go list -deps . >/dev/null
)
printf '%s\n' "$dir"
