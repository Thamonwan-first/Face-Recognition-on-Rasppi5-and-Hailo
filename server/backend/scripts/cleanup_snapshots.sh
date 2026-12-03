#!/usr/bin/env bash
# ─────────────────────────────────────────────────────────────────────────────
# Cleanup Snapshots Older Than 90 Days
# Automatically removes snapshot face crops to free up disk storage.
# Recommended to run daily via cron (e.g., at 03:00 AM).
# ─────────────────────────────────────────────────────────────────────────────
set -euo pipefail

RETENTION_DAYS=90
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"

# Target directory for server snapshots
SNAPSHOT_DIR="${PROJECT_ROOT}/server/backend/data/uploads/snapshots"

echo "=================================================="
echo "🧹 Running Snapshot Storage Cleanup (${RETENTION_DAYS} days)"
echo "Directory: ${SNAPSHOT_DIR}"
echo "Time:      $(date '+%Y-%m-%d %H:%M:%S')"
echo "=================================================="

if [ ! -d "${SNAPSHOT_DIR}" ]; then
    echo "Directory does not exist. Nothing to clean."
    exit 0
fi

# Count files older than RETENTION_DAYS
COUNT=$(find "${SNAPSHOT_DIR}" -type f -name "*.jpg" -mtime +"${RETENTION_DAYS}" | wc -l)

if [ "${COUNT}" -gt 0 ]; then
    echo "Found ${COUNT} snapshot(s) older than ${RETENTION_DAYS} days. Deleting..."
    find "${SNAPSHOT_DIR}" -type f -name "*.jpg" -mtime +"${RETENTION_DAYS}" -delete
    echo "✅ Successfully deleted ${COUNT} old snapshot(s)."
else
    echo "✅ No snapshots older than ${RETENTION_DAYS} days found."
fi
