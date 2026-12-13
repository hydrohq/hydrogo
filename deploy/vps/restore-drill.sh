#!/usr/bin/env bash
set -euo pipefail

# Automated non-destructive restore drill for HydroGo.
# Picks the newest snapshot under HYDRO_BACKUP_DIR, verifies manifest + SHA-256
# checksums, and stages the restored dataset into an isolated temporary workspace
# with fail-closed restore controls enabled.

HYDRO_BIN="${HYDRO_BIN:-/opt/hydro/bin/hydro}"
HYDRO_BACKUP_DIR="${HYDRO_BACKUP_DIR:-/var/backups/hydro}"
SNAPSHOT_DIR="${1:-}"

if [[ -z "$SNAPSHOT_DIR" ]]; then
  SNAPSHOT_DIR="$(find "$HYDRO_BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d | sort | tail -n 1)"
fi

if [[ -z "$SNAPSHOT_DIR" || ! -f "$SNAPSHOT_DIR/manifest.json" ]]; then
  echo "[hydro-restore-drill] error: no valid snapshot with manifest.json found in ${HYDRO_BACKUP_DIR}" >&2
  exit 1
fi

STAGE_PARENT="$(mktemp -d "${TMPDIR:-/tmp}/hydro-restore-drill.XXXXXX")"
trap 'rm -rf "$STAGE_PARENT"' EXIT
STAGE_DIR="${STAGE_PARENT}/staged"

echo "[hydro-restore-drill] verifying ${SNAPSHOT_DIR}"
"$HYDRO_BIN" restore verify --snapshot "$SNAPSHOT_DIR"

echo "[hydro-restore-drill] staging into isolated directory ${STAGE_DIR}"
"$HYDRO_BIN" restore stage \
  --snapshot "$SNAPSHOT_DIR" \
  --destination "$STAGE_DIR" \
  --sessions-revoked \
  --egress-quarantined \
  --old-writes-blocked

echo "[hydro-restore-drill] PASS snapshot=${SNAPSHOT_DIR}"
