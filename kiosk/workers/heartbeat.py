"""
Heartbeat Worker — reports device telemetry to Server every 3 seconds.
Implements thread-isolated SQLite connection.
"""
import sqlite3
import time
import logging
import socket
import threading
from pathlib import Path
import requests

from database import get_connection, Database
from http_utils import server_headers, server_url, ssl_verify
from metrics import MetricsTracker

logger = logging.getLogger(__name__)


def get_local_ip() -> str:
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.connect(('10.255.255.255', 1))
        ip = s.getsockname()[0]
        s.close()
        return ip
    except Exception:
        return '127.0.0.1'


class HeartbeatWorker:
    def __init__(self, db_source, config, on_heartbeat_response=None):
        self.db_source = db_source
        self.config = config
        self.on_heartbeat_response = on_heartbeat_response
        self.conn = None
        self._running = False
        self._thread = None

    def start(self):
        self._running = True
        self._thread = threading.Thread(target=self._loop, daemon=True)
        self._thread.start()
        logger.info("HeartbeatWorker started")

    def stop(self):
        self._running = False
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
            try:
                self._send_heartbeat()
            except Exception as e:
                logger.error("Heartbeat error: %s", e)

            # Sleep 3 seconds (checks _running every 0.5s for clean shutdown)
            for _ in range(6):
                if not self._running:
                    break
                time.sleep(0.5)

    def _send_heartbeat(self):
        url = server_url(self.config, "/sync/heartbeat")
        headers = server_headers(self.config)

        conn = self._get_connection()
        # Get latest sync version
        cur = conn.cursor()
        cur.execute("SELECT value FROM sync_state WHERE key = 'last_user_version'")
        row = cur.fetchone()
        applied_v = int(row["value"]) if row else 0

        payload = {
            "applied_version": applied_v,
            "sw_version": "v1.0.0",
            "model_version": "scrfd_2.5g + arcface_mobilefacenet",
            "cpu_temp": MetricsTracker.get_cpu_temperature(),
            "fps": MetricsTracker.get_fps(),
            "outbox_pending": MetricsTracker.get_outbox_pending_count(conn),
            "ip_address": get_local_ip(),
        }

        try:
            res = requests.post(url, json=payload, headers=headers, timeout=5, verify=ssl_verify(self.config))
            if res.status_code == 200:
                data = res.json()
                server_time_str = data.get("server_time")
                if server_time_str:
                    self._check_and_sync_time(server_time_str)
                self._apply_server_recognition_settings(data)
                if self.on_heartbeat_response and callable(self.on_heartbeat_response):
                    try:
                        self.on_heartbeat_response(data)
                    except Exception as cb_err:
                        logger.debug("on_heartbeat_response failed: %s", cb_err)
            logger.debug("Heartbeat sent successfully")
        except Exception as e:
            logger.debug("Heartbeat server unreachable: %s", e)

    def _apply_server_recognition_settings(self, data):
        settings = data.get("recognition_settings")
        if settings is None:
            return
        if not isinstance(settings, dict):
            logger.error("Heartbeat returned invalid recognition_settings: expected an object")
            return

        try:
            threshold, debounce_seconds = self.config.validate_recognition_settings(
                settings["recognition_threshold"],
                settings["debounce_seconds"],
            )
        except (KeyError, TypeError, ValueError) as exc:
            logger.error("Heartbeat returned invalid recognition settings: %s", exc)
            return

        values = {
            "server_recognition_threshold": str(threshold),
            "server_debounce_seconds": str(debounce_seconds),
        }
        try:
            conn = self._get_connection()
            Database(conn).set_sync_state_values(values)
        except sqlite3.Error:
            logger.exception("Could not persist server recognition settings; settings were not applied")
            return

        changed = (
            self.config.recognition_threshold != threshold
            or self.config.debounce_seconds != debounce_seconds
        )
        self.config.apply_recognition_settings(threshold, debounce_seconds)
        if changed:
            logger.info(
                "Applied server recognition settings: threshold=%.2f debounce_seconds=%d",
                threshold,
                debounce_seconds,
            )

    def _check_and_sync_time(self, server_time_str: str):
        """Check system time drift against Server and attempt sync if drifting > 5s."""
        try:
            from datetime import datetime, timezone
            import subprocess
            s_dt = datetime.fromisoformat(server_time_str.replace("Z", "+00:00"))
            local_dt = datetime.now(timezone.utc)
            drift_sec = abs((local_dt - s_dt).total_seconds())

            if drift_sec > 5.0:
                logger.warning("Clock drift detected (%.1fs off server). Attempting system time sync...", drift_sec)
                # Formatted time for `date -u -s`
                formatted_utc = s_dt.strftime("%Y-%m-%d %H:%M:%S")
                res = subprocess.run(["sudo", "date", "-u", "-s", formatted_utc], capture_output=True, text=True)
                if res.returncode == 0:
                    logger.info("System clock synchronized with server: %s UTC", formatted_utc)
                else:
                    logger.debug("Automatic date sync skipped (requires sudo or permission): %s", res.stderr.strip())
        except Exception as e:
            logger.debug("Clock drift check failed: %s", e)
