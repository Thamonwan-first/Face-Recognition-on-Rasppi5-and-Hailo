CREATE TABLE IF NOT EXISTS device_metrics_history (
    id BIGSERIAL PRIMARY KEY,
    device_id VARCHAR(64) NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    cpu_temp DOUBLE PRECISION,
    fps DOUBLE PRECISION,
    outbox_pending INTEGER NOT NULL DEFAULT 0,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_device_metrics_history_device_time
    ON device_metrics_history(device_id, recorded_at DESC);
