#!/usr/bin/env bash
set -euo pipefail

# Package-specific floors prevent a broad repository average from hiding
# regressions in security and member paths.
targets=(
  ".:70.0"
  "hydrotest:75.0"
  "internal/search:70.0"
  "internal/realtime:70.0"
  "internal/workflows:70.0"
  "internal/workflows/sqlstore:60.0"
  "internal/auth:58.0"
  "internal/auth/sqlstore:65.0"
  "internal/backup:58.0"
  "internal/collections:64.0"
  "internal/database:55.0"
  "internal/mcp:64.0"
  "internal/media:60.0"
  "internal/trash/transport:65.0"
  "internal/verify:60.0"
  "internal/webhooks:65.0"
  "modules/commerce:65.0"
  "modules/ledger/transport:65.0"
  "modules/members/transport:65.0"
  "modules/news/repository/sqlstore:60.0"
  "modules/pages/transport:55.0"
  "modules/site/repository/sqlstore:60.0"
)
tmp_root="${TMPDIR:-/tmp}/hydrogo-risk-coverage-$$"
mkdir -p "$tmp_root"
trap 'rm -rf "$tmp_root"' EXIT

for target in "${targets[@]}"; do
  package="${target%%:*}"
  floor="${target##*:}"
  profile="$tmp_root/$(echo "$package" | tr '/' '_').out"
  echo "==> risk coverage $package (floor ${floor}%)"
  go test "./$package" -covermode=atomic -coverprofile="$profile"
  actual="$(go tool cover -func="$profile" | awk '/^total:/ {gsub("%", "", $3); print $3}')"
  if [[ -z "$actual" ]]; then
    echo "risk coverage: unable to read total for $package" >&2
    exit 1
  fi
  if ! awk -v actual="$actual" -v floor="$floor" 'BEGIN { exit !(actual + 0 >= floor + 0) }'; then
    echo "risk coverage: $package is ${actual}% (floor ${floor}%)" >&2
    exit 1
  fi
  echo "PASS: $package ${actual}% >= ${floor}%"
done

echo "PASS: risk-weighted coverage floors"
