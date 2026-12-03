#!/usr/bin/env bash
set -euo pipefail

# This is a frozen benchmark input, not a dependency of NilAway.
export GOENV=off GOWORK=off GO111MODULE=on GOTOOLCHAIN=local
export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
export GOPRIVATE='' GONOPROXY=none GONOSUMDB=none
export GOFLAGS=-mod=readonly GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0

fx=go.uber.org/fx
version=v1.24.0
sum=h1:wE8mruvpg2kiiL1Vqd0CC+tr0/24XIB10Iwp2lLWzkg=
mod_sum=h1:AmDeGyS+ZARGKM4tlH4FY2Jr63VjbEDJHtqXTGP5hbo=
module=$(go mod download -json "$fx@$version")
dir=$(jq -er --arg sum "$sum" --arg mod_sum "$mod_sum" '
  select(.Sum == $sum and .GoModSum == $mod_sum)
  | .Dir | select(type == "string" and length > 0)
' <<< "$module") || {
  echo "Failed to verify the pinned Fx benchmark module" >&2
  exit 1
}

(
  cd "$dir"
  go list -deps . >/dev/null
)

# Check the extracted source, not just cached download metadata. Go verifies
# Fx itself only when it is a dependency, not when it is the main module.
verifier=$(mktemp -d)
trap 'rm -f -- "$verifier/go.mod" "$verifier/go.sum"; rmdir -- "$verifier"' EXIT
printf 'module benchmark-verifier\n\ngo 1.22\n\nrequire %s %s\n' "$fx" "$version" > "$verifier/go.mod"
printf '%s %s %s\n%s %s/go.mod %s\n' "$fx" "$version" "$sum" "$fx" "$version" "$mod_sum" > "$verifier/go.sum"
(
  cd "$verifier"
  GOPROXY=off go mod verify >&2
)

printf '%s\n' "$dir"
