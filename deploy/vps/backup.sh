#!/usr/bin/env bash
set -euo pipefail

# Automated single-VPS backup script for HydroGo.
# Runs `hydro backup auto`, verifies the newest snapshot's integrity,
# and applies snapshot retention (`hydro backup prune`).

HYDRO_BIN="${HYDRO_BIN:-/opt/hydro/bin/hydro}"
HYDRO_CONFIG="${HYDRO_CONFIG:-/opt/hydro/config.yaml}"
HYDRO_ENV="${HYDRO_ENV:-/etc/hydro/hydro.env}"
HYDRO_BACKUP_DIR="${HYDRO_BACKUP_DIR:-/var/backups/hydro}"
HYDRO_BACKUP_KEEP="${HYDRO_BACKUP_KEEP:-14}"

if [[ -r "$HYDRO_ENV" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "$HYDRO_ENV"
  set +a
fi

mkdir -p "$HYDRO_BACKUP_DIR"

STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
DEST_DIR="${HYDRO_BACKUP_DIR%/}/${STAMP}"

echo "[hydro-backup] creating snapshot at ${DEST_DIR}"
"$HYDRO_BIN" backup auto --config "$HYDRO_CONFIG" --destination "$DEST_DIR"

echo "[hydro-backup] verifying snapshot ${DEST_DIR}"
"$HYDRO_BIN" restore verify --snapshot "$DEST_DIR"

echo "[hydro-backup] applying retention policy (keep=${HYDRO_BACKUP_KEEP})"
"$HYDRO_BIN" backup prune --root "$HYDRO_BACKUP_DIR" --keep "$HYDRO_BACKUP_KEEP" --confirm

echo "[hydro-backup] completed ${DEST_DIR}"
