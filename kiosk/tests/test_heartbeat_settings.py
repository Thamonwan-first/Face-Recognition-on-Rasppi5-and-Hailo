import sys
import tempfile
from pathlib import Path

import pytest

KIOSK_DIR = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(KIOSK_DIR))

from config import KioskConfig
from database import Database, get_connection, init_db
from workers.heartbeat import HeartbeatWorker


def test_heartbeat_applies_and_persists_server_recognition_settings():
    with tempfile.TemporaryDirectory() as temp_dir:
        db_path = Path(temp_dir) / "kiosk.db"
        init_db(db_path).close()
        config = KioskConfig()
        worker = HeartbeatWorker(db_path, config)

        worker._apply_server_recognition_settings(
            {
                "recognition_settings": {
                    "recognition_threshold": 0.61,
                    "debounce_seconds": 12,
                }
            }
        )

        assert config.recognition_threshold == 0.61
        assert config.debounce_seconds == 12

        db = Database(get_connection(db_path))
        assert db.get_sync_state_value("server_recognition_threshold") == "0.61"
        assert db.get_sync_state_value("server_debounce_seconds") == "12"
        db.conn.close()
        worker.stop()


def test_invalid_heartbeat_recognition_settings_are_not_applied_or_saved():
    with tempfile.TemporaryDirectory() as temp_dir:
        db_path = Path(temp_dir) / "kiosk.db"
        init_db(db_path).close()
        config = KioskConfig()
        worker = HeartbeatWorker(db_path, config)

        worker._apply_server_recognition_settings(
            {
                "recognition_settings": {
                    "recognition_threshold": 1.2,
                    "debounce_seconds": 12,
                }
            }
        )

        assert config.recognition_threshold == 0.52
        assert config.debounce_seconds == 5
        assert worker.conn is None
        worker.stop()


@pytest.mark.parametrize(
    ("threshold", "debounce_seconds"),
    [(0.29, 5), (0.96, 5), (0.52, 4), (0.52, 601), (True, 5), (0.52, 5.0)],
)
def test_recognition_settings_reject_values_outside_supported_range(threshold, debounce_seconds):
    with pytest.raises(ValueError):
        KioskConfig.validate_recognition_settings(threshold, debounce_seconds)
