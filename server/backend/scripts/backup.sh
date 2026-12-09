#!/bin/sh
# ─────────────────────────────────────────────────────────────────────────────
# Backup PostgreSQL Database & /app/data Uploads from Docker Compose
# ─────────────────────────────────────────────────────────────────────────────
# Usage:
#   ./server/backend/scripts/backup.sh          # Dev (docker-compose.yml)
#   ./server/backend/scripts/backup.sh --prod   # Prod (docker-compose.prod.yml)
#
# Env overrides:
#   BACKUP_DIR=/path/to/backups   RETENTION_DAYS=14   COMPOSE_FILE=docker-compose.prod.yml
# ─────────────────────────────────────────────────────────────────────────────
set -eu

RETENTION_DAYS="${RETENTION_DAYS:-14}"
COMPOSE_FILE="${COMPOSE_FILE:-docker-compose.yml}"

for arg in "$@"; do
    case "${arg}" in
        --prod)
            COMPOSE_FILE="docker-compose.prod.yml"
            ;;
        -h|--help)
            echo "Usage: $0 [--prod]"
            echo "Env:   BACKUP_DIR=<dir>  RETENTION_DAYS=<days> (default: 14)  COMPOSE_FILE=<file>"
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

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
PROJECT_ROOT="$(CDPATH= cd -- "${SCRIPT_DIR}/../../.." && pwd)"
BACKUP_DIR="${BACKUP_DIR:-${PROJECT_ROOT}/backups}"

case "${COMPOSE_FILE}" in
    /*) COMPOSE_PATH="${COMPOSE_FILE}" ;;
    *)  COMPOSE_PATH="${PROJECT_ROOT}/${COMPOSE_FILE}" ;;
esac

if [ -f "${PROJECT_ROOT}/.env" ]; then
    set -a
    # shellcheck disable=SC1091
    . "${PROJECT_ROOT}/.env"
    set +a
fi

TARGET_DB_USER="${DB_USER:-attendance_app}"
TARGET_DB_NAME="${DB_NAME:-attendance}"

if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then
    echo "Error: Docker daemon is not running or inaccessible." >&2
    exit 1
fi

TIMESTAMP="$(date '+%Y-%m-%d_%H%M%S')"
TARGET_DIR="${BACKUP_DIR}/${TIMESTAMP}"
mkdir -p "${BACKUP_DIR}"
chmod 700 "${BACKUP_DIR}"
mkdir -p "${TARGET_DIR}"

TMP_SQL="${TARGET_DIR}/postgres.sql.tmp"
cleanup() {
    rm -f -- "${TMP_SQL}"
}
trap cleanup EXIT INT TERM

echo "=================================================="
echo "📦 Starting Backup (${COMPOSE_FILE})"
echo "Destination: ${TARGET_DIR}"
echo "=================================================="

echo "1/3 Dumping PostgreSQL (${TARGET_DB_NAME})..."
docker compose -f "${COMPOSE_PATH}" exec -T postgres \
    pg_dump -U "${TARGET_DB_USER}" -d "${TARGET_DB_NAME}" \
    --clean --if-exists --no-owner --no-privileges \
    > "${TMP_SQL}"
gzip -c "${TMP_SQL}" > "${TARGET_DIR}/postgres.sql.gz"
rm -f -- "${TMP_SQL}"

echo "2/3 Archiving /app/data from server container..."
docker compose -f "${COMPOSE_PATH}" exec -T server \
    tar -czf - -C /app data \
    > "${TARGET_DIR}/server-data.tar.gz"

echo "3/3 Pruning backups older than ${RETENTION_DAYS} days..."
find "${BACKUP_DIR}" -mindepth 1 -maxdepth 1 -type d -mtime +"${RETENTION_DAYS}" -exec rm -rf -- {} +

echo "✅ Backup complete:"
ls -lh "${TARGET_DIR}"
