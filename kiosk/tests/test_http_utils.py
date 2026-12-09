import sys
from pathlib import Path
from types import SimpleNamespace

KIOSK_DIR = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(KIOSK_DIR))

from http_utils import server_headers, server_url, ssl_verify


def test_server_request_helpers_support_config_objects():
    config = SimpleNamespace(server_url="https://example.test/", api_key="secret")

    assert server_url(config, "/sync/events") == "https://example.test/sync/events"
    assert server_headers(config) == {
        "X-API-Key": "secret",
        "Content-Type": "application/json",
    }
    assert server_headers(config, json_content=False) == {"X-API-Key": "secret"}
    assert ssl_verify(config) is True


def test_kiosk_config_ssl_verify_defaults_to_true(tmp_path):
    from config import KioskConfig

    cfg_default = KioskConfig(ca_cert="", verify_ssl=True)
    assert cfg_default.ssl_verify is True

    ca_file = tmp_path / "ca.pem"
    ca_file.write_text("dummy-cert", encoding="utf-8")
    cfg_ca = KioskConfig(ca_cert=str(ca_file), verify_ssl=True)
    assert cfg_ca.ssl_verify == str(ca_file)

    cfg_disabled = KioskConfig(ca_cert=str(ca_file), verify_ssl=False)
    assert cfg_disabled.ssl_verify is False


def test_server_request_helpers_use_config_methods_when_available():
    class Config:
        def get_url(self, endpoint):
            return f"custom:{endpoint}"

        def get_headers(self, json_content=True):
            return {"json": json_content}

        ssl_verify = "/tmp/server-ca.pem"

    config = Config()

    assert server_url(config, "relative/path") == "custom:relative/path"
    assert server_headers(config) == {"json": True}
    assert server_headers(config, json_content=False) == {"json": False}
    assert ssl_verify(config) == "/tmp/server-ca.pem"
