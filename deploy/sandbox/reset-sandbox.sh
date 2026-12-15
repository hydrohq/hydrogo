#!/usr/bin/env bash
set -euo pipefail

# Atomically rebuilds a clean HydroGo sandbox database and restarts the sandbox unit.
# Expects HYDRO_DEMO_PASSWORD (and optional HYDRO_DEMO_EMAIL) from the protected env file.

HYDRO_BIN="${HYDRO_BIN:-/opt/hydro-sandbox/bin/hydro}"
SANDBOX_DIR="${SANDBOX_DIR:-/opt/hydro-sandbox}"
HYDRO_CONFIG="${HYDRO_CONFIG:-${SANDBOX_DIR}/config.yaml}"
HYDRO_ENV="${HYDRO_ENV:-/etc/hydro-sandbox/sandbox.env}"
HYDRO_DEMO_EMAIL="${HYDRO_DEMO_EMAIL:-demo@hydrogo.dev}"
SERVICE_NAME="${SERVICE_NAME:-hydro-sandbox.service}"

if [[ -r "$HYDRO_ENV" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "$HYDRO_ENV"
  set +a
fi

if [[ -z "${HYDRO_DEMO_PASSWORD:-}" ]]; then
  echo "[hydro-sandbox-reset] error: HYDRO_DEMO_PASSWORD must be set in ${HYDRO_ENV}" >&2
  exit 1
fi

STAGING_DIR="$(mktemp -d "${TMPDIR:-/tmp}/hydro-sandbox-reset.XXXXXX")"
trap 'rm -rf "$STAGING_DIR"' EXIT

STAGING_DB="${STAGING_DIR}/sandbox.db"
TARGET_DB="${SANDBOX_DIR}/data/sandbox.db"

mkdir -p "${SANDBOX_DIR}/data" "${SANDBOX_DIR}/data/media"

STAGING_CONFIG="${STAGING_DIR}/config.yaml"
# The sandbox config already contains database.dsn; passing --database-dsn as
# well is rejected as two secret sources. Derive a staging config instead.
sed "s|^  dsn:.*|  dsn: \"${STAGING_DB}\"|" "$HYDRO_CONFIG" > "$STAGING_CONFIG"

echo "[hydro-sandbox-reset] preparing clean database"
"$HYDRO_BIN" migrate --config "$STAGING_CONFIG"
"$HYDRO_BIN" seed --config "$STAGING_CONFIG" --confirm-demo --clean --force-prod
printf '%s\n' "$HYDRO_DEMO_PASSWORD" | "$HYDRO_BIN" create-admin --config "$STAGING_CONFIG" --email "$HYDRO_DEMO_EMAIL" --password-stdin

echo "[hydro-sandbox-reset] swapping database and restarting ${SERVICE_NAME}"
systemctl stop "$SERVICE_NAME" || true
rm -f "${TARGET_DB}-wal" "${TARGET_DB}-shm"
install -m 0640 "$STAGING_DB" "$TARGET_DB"
if id hydro-sandbox >/dev/null 2>&1; then
  chown hydro-sandbox:hydro-sandbox "$TARGET_DB"
fi
systemctl start "$SERVICE_NAME"

echo "[hydro-sandbox-reset] reset completed cleanly"
