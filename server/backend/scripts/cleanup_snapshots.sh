#!/bin/sh
# ─────────────────────────────────────────────────────────────────────────────
# Cleanup Snapshots Older Than RETENTION_DAYS (default: 90)
# Automatically removes snapshot face crops (including unrecognized/) to free
# up disk storage. Works both on the host and inside the Docker server container.
#
# Usage:
#   ./server/backend/scripts/cleanup_snapshots.sh            # Host / in-container path
#   ./server/backend/scripts/cleanup_snapshots.sh --docker   # Run inside Docker Compose 'server'
#   SNAPSHOT_DIR=/custom/path RETENTION_DAYS=30 ./server/backend/scripts/cleanup_snapshots.sh
# ─────────────────────────────────────────────────────────────────────────────
set -eu

RETENTION_DAYS="${RETENTION_DAYS:-90}"
USE_DOCKER=0

for arg in "$@"; do
    case "${arg}" in
        --docker)
            USE_DOCKER=1
            ;;
        -h|--help)
            echo "Usage: $0 [--docker]"
            echo "Env:   SNAPSHOT_DIR=<dir>  RETENTION_DAYS=<days> (default: 90)"
            exit 0
            ;;
        *)
            echo "Unknown option: ${arg}" >&2
            exit 1
            ;;
    esac
done

case "${RETENTION_DAYS}" in
    ''|*[!0-9]*)
        echo "Invalid RETENTION_DAYS: ${RETENTION_DAYS} (must be a non-negative integer)" >&2
        exit 1
        ;;
esac

if [ -n "${0:-}" ] && [ -f "$0" ]; then
    SCRIPT_PATH="$0"
    SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "${SCRIPT_PATH}")" && pwd)"
    PROJECT_ROOT="$(CDPATH= cd -- "${SCRIPT_DIR}/../../.." && pwd)"
else
    SCRIPT_PATH=""
    PROJECT_ROOT="$(pwd)"
fi

if [ "${USE_DOCKER}" -eq 1 ]; then
    if [ -z "${SCRIPT_PATH}" ]; then
        echo "--docker must be invoked from the host script file." >&2
        exit 1
    fi
    TARGET_IN_CONTAINER="${SNAPSHOT_DIR:-/app/data/uploads/snapshots}"
    exec docker compose -f "${PROJECT_ROOT}/docker-compose.yml" exec -T \
        -e "RETENTION_DAYS=${RETENTION_DAYS}" \
        -e "SNAPSHOT_DIR=${TARGET_IN_CONTAINER}" \
        server sh -s < "${SCRIPT_PATH}"
fi

# Resolve target directory: explicit SNAPSHOT_DIR > container /app/data > host path
if [ -z "${SNAPSHOT_DIR:-}" ]; then
    if [ -d "/app/data/uploads/snapshots" ]; then
        SNAPSHOT_DIR="/app/data/uploads/snapshots"
    else
        SNAPSHOT_DIR="${PROJECT_ROOT}/server/backend/data/uploads/snapshots"
    fi
fi

echo "=================================================="
echo "🧹 Running Snapshot Storage Cleanup (${RETENTION_DAYS} days)"
echo "Directory: ${SNAPSHOT_DIR}"
echo "Time:      $(date '+%Y-%m-%d %H:%M:%S')"
echo "=================================================="

if [ ! -d "${SNAPSHOT_DIR}" ]; then
    echo "Directory does not exist. Nothing to clean."
    exit 0
fi

# Count and remove matching .jpg files older than RETENTION_DAYS (POSIX find for Alpine/Host)
COUNT="$(find "${SNAPSHOT_DIR}" -type f -name '*.jpg' -mtime +"${RETENTION_DAYS}" | wc -l | tr -d ' ')"

if [ "${COUNT}" -gt 0 ]; then
    echo "Found ${COUNT} snapshot(s) older than ${RETENTION_DAYS} days. Deleting..."
    find "${SNAPSHOT_DIR}" -type f -name '*.jpg' -mtime +"${RETENTION_DAYS}" -exec rm -f -- {} +
    echo "✅ Successfully deleted ${COUNT} old snapshot(s)."
else
    echo "✅ No snapshots older than ${RETENTION_DAYS} days found."
fi
