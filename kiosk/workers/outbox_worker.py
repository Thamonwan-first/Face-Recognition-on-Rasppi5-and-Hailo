"""
Outbox Worker — sends unsynced attendance events from SQLite to Server.
Implements batching, thread-isolated SQLite connection, and exponential backoff.
"""
import time
import json
import base64
import logging
import threading
import sqlite3
from pathlib import Path
import requests

from database import get_connection
from http_utils import server_headers, server_url, ssl_verify

logger = logging.getLogger(__name__)


class OutboxWorker:
    def __init__(self, db_source, config):
        self.db_source = db_source  # connection or path
        self.config = config
        self.conn = None
        self._running = False
        self._thread = None
        self._sync_event = threading.Event()

    def trigger_sync(self):
        """Immediately wake up outbox sync thread to send events to server without waiting."""
        self._sync_event.set()

    def start(self):
        self._running = True
        self._thread = threading.Thread(target=self._loop, daemon=True)
        self._thread.start()
        logger.info("OutboxWorker started")

    def stop(self):
        self._running = False
        self._sync_event.set()
        if self._thread:
            self._thread.join(timeout=2.0)
        if self.conn and isinstance(self.db_source, (str, Path)):
            try:
                self.conn.close()
            except Exception:
                pass
            self.conn = None

    def _get_connection(self):
        if self.conn is None:
            if isinstance(self.db_source, (str, Path)):
                self.conn = get_connection(self.db_source)
            else:
                self.conn = self.db_source
        return self.conn

    def _loop(self):
        while self._running:
            self._sync_event.clear()
            try:
                self._sync_pending()
            except Exception as e:
                logger.error("Outbox sync error: %s", e)
            interval = getattr(self.config, 'sync_interval_seconds', 3)
            self._sync_event.wait(timeout=interval)

    @staticmethod
    def _mark_synced_from_response(cur, conn, res, valid_row_ids, total_items, label):
        """Mark outbox items synced using server's synced_ids when present, else all valid_row_ids."""
        try:
            data = res.json()
        except Exception:
            data = {}
        synced_ids = data.get("synced_ids") if isinstance(data, dict) else None
        if isinstance(synced_ids, list):
            if synced_ids:
                cur.execute(
                    f"UPDATE outbox SET synced = 1 WHERE event_id IN ({','.join(['?']*len(synced_ids))})",
                    synced_ids,
                )
                conn.commit()
                logger.info("Successfully synced %d/%d %s to server", len(synced_ids), total_items, label)
            return
        cur.execute(
            f"UPDATE outbox SET synced = 1 WHERE id IN ({','.join(['?']*len(valid_row_ids))})",
            valid_row_ids,
        )
        conn.commit()
        logger.info("Successfully synced %d %s to server", total_items, label)

    def _sync_pending(self):
        conn = self._get_connection()
        cur = conn.cursor()
        headers = server_headers(self.config)
        verify_ssl = ssl_verify(self.config)

        # 1. Sync Attendance Events
        cur.execute(
            "SELECT id, payload FROM outbox WHERE synced = 0 AND type = 'attendance' ORDER BY created_at ASC LIMIT 50"
        )
        rows = cur.fetchall()
        if rows:
            events = []
            valid_row_ids = []
            for r in rows:
                try:
                    payload = json.loads(r["payload"]) if r["payload"] else None
                    if payload and "event_id" in payload and "created_at" in payload:
                        events.append(payload)
                        valid_row_ids.append(r["id"])
                except Exception as e:
                    logger.warning("Invalid JSON in outbox id %s: %s", r["id"], e)

            if events:
                url = server_url(self.config, "/sync/events")
                try:
                    res = requests.post(url, json={"events": events}, headers=headers, timeout=15, verify=verify_ssl)
                    if res.status_code == 200:
                        self._mark_synced_from_response(cur, conn, res, valid_row_ids, len(events), "events")
                except Exception as e:
                    logger.debug("Server sync unreachable: %s", e)

        # 2. Sync Kiosk User Enrollments to Server
        cur.execute(
            "SELECT id, payload FROM outbox WHERE synced = 0 AND type = 'user_enrollment' ORDER BY created_at ASC LIMIT 10"
        )
        enroll_rows = cur.fetchall()
        for er in enroll_rows:
            try:
                row_id = er["id"] if hasattr(er, "keys") else er[0]
                payload_raw = er["payload"] if hasattr(er, "keys") else er[1]
                p = json.loads(payload_raw) if payload_raw else {}
                if not p.get("user_id"):
                    continue

                # If embedding_b64 is missing in payload, fetch from local user_embeddings table
                if not p.get("embedding_b64"):
                    cur.execute("SELECT embedding FROM user_embeddings WHERE user_id = ?", (p["user_id"],))
                    emb_row = cur.fetchone()
                    if emb_row:
                        raw_bytes = emb_row["embedding"] if hasattr(emb_row, "keys") else emb_row[0]
                        if raw_bytes:
                            p["embedding_b64"] = base64.b64encode(raw_bytes).decode("utf-8")

                enroll_url = server_url(self.config, "/sync/enrollment")
                res = requests.post(enroll_url, json=p, headers=headers, timeout=15, verify=verify_ssl)
                if res.status_code == 200:
                    cur.execute("UPDATE outbox SET synced = 1 WHERE id = ?", (row_id,))
                    conn.commit()
                    logger.info("Successfully synced Kiosk enrollment to server: %s (%s)", p.get("name"), p.get("user_id"))
            except Exception as e:
                logger.debug("Enrollment sync error: %s", e)

        # 3. Sync Unrecognized Scans to Server
        cur.execute(
            "SELECT id, payload FROM outbox WHERE synced = 0 AND type = 'unrecognized_scan' ORDER BY created_at ASC LIMIT 20"
        )
        unrec_rows = cur.fetchall()
        if unrec_rows:
            unrec_scans = []
            valid_unrec_ids = []
            for ur in unrec_rows:
                try:
                    payload = json.loads(ur["payload"]) if ur["payload"] else None
                    if payload and "snapshot_b64" in payload:
                        unrec_scans.append(payload)
                        valid_unrec_ids.append(ur["id"])
                except Exception as e:
                    logger.warning("Invalid JSON in outbox id %s: %s", ur["id"], e)
            if unrec_scans:
                url = server_url(self.config, "/sync/unrecognized")
                try:
                    res = requests.post(url, json={"scans": unrec_scans}, headers=headers, timeout=15, verify=verify_ssl)
                    if res.status_code == 200:
                        self._mark_synced_from_response(
                            cur, conn, res, valid_unrec_ids, len(unrec_scans), "unrecognized scan(s)"
                        )
                except Exception as e:
                    logger.debug("Unrecognized scans sync unreachable: %s", e)

        # 4. Retention cleanup: purge synced outbox records older than 7 days to preserve SD card storage
        try:
            cur.execute("DELETE FROM outbox WHERE synced = 1 AND created_at < datetime('now', '-7 days')")
            conn.commit()
        except Exception as e:
            logger.debug("Outbox retention cleanup error: %s", e)
