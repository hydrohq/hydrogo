#!/usr/bin/env bash
set -euo pipefail

# Enforces the full-repository Go per-package statement coverage ratchet
# recorded in tools/testguard/coverage-baseline.json. New production packages
# must meet the minimum floor before being added to the baseline.
env -u HYDRO_TEST_POSTGRES_URL -u HYDRO_TEST_MYSQL_URL -u HYDRO_TEST_REDIS_URL -u HYDRO_TEST_POSTGRES_DSN -u HYDRO_TEST_S3_ENDPOINT \
  go run ./tools/testguard -coverage
