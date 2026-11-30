#!/usr/bin/env bash
set -euo pipefail

# This is a frozen benchmark input, not a dependency of NilAway.
export GOENV=off GOWORK=off GO111MODULE=on GOTOOLCHAIN=local
export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
export GOPRIVATE='' GONOPROXY=none GONOSUMDB=none
export GOFLAGS=-mod=readonly GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0

module=$(go mod download -json go.uber.org/fx@v1.24.0)
dir=$(jq -er '
  select(.Sum == "h1:wE8mruvpg2kiiL1Vqd0CC+tr0/24XIB10Iwp2lLWzkg=" and
         .GoModSum == "h1:AmDeGyS+ZARGKM4tlH4FY2Jr63VjbEDJHtqXTGP5hbo=")
  | .Dir | select(type == "string" and length > 0)
' <<< "$module") || {
  echo "Failed to verify the pinned Fx benchmark module" >&2
  exit 1
}

(
  cd "$dir"
  go list -deps . >/dev/null
)
printf '%s\n' "$dir"
