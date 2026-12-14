package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/repository"
)

type adminRepo struct {
	db *sql.DB
}

func NewAdminRepository(db *sql.DB) repository.AdminRepository {
	return &adminRepo{db: db}
}

func scanAdmin(row rowScanner) (*entity.Admin, error) {
	var a entity.Admin
	var lastLogin sql.NullTime
	var permsStr sql.NullString
	if err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &permsStr, &a.CreatedAt, &lastLogin); err != nil {
		if err == sql.ErrNoRows {
			return nil, entity.ErrNotFound
		}
		return nil, err
	}
	if lastLogin.Valid {
		a.LastLogin = &lastLogin.Time
	}
	if permsStr.Valid && permsStr.String != "" {
		_ = json.Unmarshal([]byte(permsStr.String), &a.Permissions)
	}
	if a.Permissions == nil {
		a.Permissions = []string{}
	}
	return &a, nil
}

func (r *adminRepo) GetByUsername(ctx context.Context, username string) (*entity.Admin, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, username, password_hash, role, permissions, created_at, last_login FROM admins WHERE username = $1", username)
	return scanAdmin(row)
}

func (r *adminRepo) GetByID(ctx context.Context, id string) (*entity.Admin, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, username, password_hash, role, permissions, created_at, last_login FROM admins WHERE id = $1", id)
	return scanAdmin(row)
}

func (r *adminRepo) List(ctx context.Context) ([]*entity.Admin, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, username, password_hash, role, permissions, created_at, last_login FROM admins ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var admins []*entity.Admin
	for rows.Next() {
		a, err := scanAdmin(rows)
		if err != nil {
			return nil, err
		}
		admins = append(admins, a)
	}
	return admins, nil
}

func (r *adminRepo) Create(ctx context.Context, admin *entity.Admin) error {
	permsBytes, _ := json.Marshal(admin.Permissions)
	_, err := r.db.ExecContext(ctx, "INSERT INTO admins (id, username, password_hash, role, permissions, created_at) VALUES ($1, $2, $3, $4, $5, $6)",
		admin.ID, admin.Username, admin.PasswordHash, admin.Role, string(permsBytes), admin.CreatedAt)
	return err
}

func (r *adminRepo) Update(ctx context.Context, admin *entity.Admin) error {
	permsBytes, _ := json.Marshal(admin.Permissions)
	_, err := r.db.ExecContext(ctx, "UPDATE admins SET role = $1, permissions = $2 WHERE id = $3",
		admin.Role, string(permsBytes), admin.ID)
	return err
}

func (r *adminRepo) UpdatePassword(ctx context.Context, id string, passwordHash string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE admins SET password_hash = $1 WHERE id = $2", passwordHash, id)
	return err
}

func (r *adminRepo) UpdateLastLogin(ctx context.Context, id string, lastLogin time.Time) error {
	_, err := r.db.ExecContext(ctx, "UPDATE admins SET last_login = $1 WHERE id = $2", lastLogin, id)
	return err
}

func (r *adminRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM admins WHERE id = $1", id)
	return err
}

// ---------------- Device Repo ----------------

const maxLiveMetricPoints = 120

type deviceRepo struct {
	db         *sql.DB
	liveMu     sync.RWMutex
	liveBuffer map[string][]*entity.DeviceMetricPoint
}

func NewDeviceRepository(db *sql.DB) repository.DeviceRepository {
	return &deviceRepo{
		db:         db,
		liveBuffer: make(map[string][]*entity.DeviceMetricPoint),
	}
}

func (r *deviceRepo) GetByID(ctx context.Context, id string) (*entity.Device, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, name, location, direction, COALESCE(mode, 'attendance'), api_key_hash, status, ip_address, last_seen, created_at, revoked_at FROM devices WHERE id = $1", id)
	return scanDeviceRow(row)
}

func (r *deviceRepo) GetByApiKeyHash(ctx context.Context, hash string) (*entity.Device, error) {
	row := r.db.QueryRowContext(ctx, "SELECT id, name, location, direction, COALESCE(mode, 'attendance'), api_key_hash, status, ip_address, last_seen, created_at, revoked_at FROM devices WHERE api_key_hash = $1 AND status != 'revoked'", hash)
	return scanDeviceRow(row)
}

func scanDeviceRow(row *sql.Row) (*entity.Device, error) {
	var d entity.Device
	var lastSeen, revokedAt sql.NullTime
	var ipAddr sql.NullString
	if err := row.Scan(&d.ID, &d.Name, &d.Location, &d.Direction, &d.Mode, &d.ApiKeyHash, &d.Status, &ipAddr, &lastSeen, &d.CreatedAt, &revokedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, entity.ErrNotFound
		}
		return nil, err
	}
	if ipAddr.Valid {
		d.IPAddress = ipAddr.String
	}
	if lastSeen.Valid {
		d.LastSeen = &lastSeen.Time
	}
	if revokedAt.Valid {
		d.RevokedAt = &revokedAt.Time
	}
	return &d, nil
}

func (r *deviceRepo) List(ctx context.Context) ([]*entity.Device, error) {
	query := `
	SELECT d.id, d.name, d.location, d.direction, COALESCE(d.mode, 'attendance'), d.api_key_hash, d.status, d.ip_address, d.last_seen, d.created_at, d.revoked_at,
	       s.applied_version, s.model_version, s.sw_version, s.cpu_temp, s.fps, s.outbox_pending, s.updated_at
	FROM devices d
	LEFT JOIN device_state s ON d.id = s.device_id
	ORDER BY d.created_at DESC
	`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []*entity.Device
	for rows.Next() {
		var d entity.Device
		var lastSeen, revokedAt sql.NullTime
		var ipAddr sql.NullString
		var appliedV, outboxPending sql.NullInt64
		var modelV, swV sql.NullString
		var cpuTemp, fps sql.NullFloat64
		var stateUpdated sql.NullTime

		if err := rows.Scan(
			&d.ID, &d.Name, &d.Location, &d.Direction, &d.Mode, &d.ApiKeyHash, &d.Status, &ipAddr, &lastSeen, &d.CreatedAt, &revokedAt,
			&appliedV, &modelV, &swV, &cpuTemp, &fps, &outboxPending, &stateUpdated,
		); err != nil {
			return nil, err
		}

		if ipAddr.Valid {
			d.IPAddress = ipAddr.String
		}
		if lastSeen.Valid {
			d.LastSeen = &lastSeen.Time
		}
		if revokedAt.Valid {
			d.RevokedAt = &revokedAt.Time
		}

		if appliedV.Valid {
			st := &entity.DeviceState{
				DeviceID:       d.ID,
				AppliedVersion: int(appliedV.Int64),
				ModelVersion:   modelV.String,
				SwVersion:      swV.String,
				OutboxPending:  int(outboxPending.Int64),
			}
			if cpuTemp.Valid {
				st.CPUTemp = &cpuTemp.Float64
			}
			if fps.Valid {
				st.FPS = &fps.Float64
			}
			if stateUpdated.Valid {
				st.UpdatedAt = stateUpdated.Time
			}
			d.State = st
		}

		devices = append(devices, &d)
	}
	return devices, nil
}

func (r *deviceRepo) Create(ctx context.Context, device *entity.Device) error {
	if device.Mode == "" {
		device.Mode = "attendance"
	}
	query := `
	INSERT INTO devices (id, name, location, direction, mode, api_key_hash, status, ip_address, created_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`
	_, err := r.db.ExecContext(ctx, query,
		device.ID, device.Name, device.Location, device.Direction, device.Mode, device.ApiKeyHash, device.Status, device.IPAddress, device.CreatedAt)
	if err != nil {
		return err
	}
	_, _ = r.db.ExecContext(ctx, "INSERT INTO device_state (device_id, applied_version, updated_at) VALUES ($1, 0, $2) ON CONFLICT(device_id) DO NOTHING", device.ID, device.CreatedAt)
	return nil
}

func (r *deviceRepo) Update(ctx context.Context, device *entity.Device) error {
	if device.Mode == "" {
		device.Mode = "attendance"
	}
	if device.Direction == "" {
		device.Direction = "AUTO"
	}
	query := `
	UPDATE devices
	SET name = $1, location = $2, direction = $3, mode = $4
	WHERE id = $5
	`
	_, err := r.db.ExecContext(ctx, query, device.Name, device.Location, device.Direction, device.Mode, device.ID)
	return err
}

func (r *deviceRepo) UpdateMode(ctx context.Context, id string, mode string) error {
	if mode == "" {
		mode = "attendance"
	}
	_, err := r.db.ExecContext(ctx, "UPDATE devices SET mode = $1 WHERE id = $2", mode, id)
	return err
}

func (r *deviceRepo) UpdateStatus(ctx context.Context, id string, status string, lastSeen time.Time) error {
	_, err := r.db.ExecContext(ctx, "UPDATE devices SET status = $1, last_seen = $2 WHERE id = $3", status, lastSeen, id)
	return err
}

func (r *deviceRepo) UpdateIPAddress(ctx context.Context, id string, ip string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE devices SET ip_address = $1 WHERE id = $2", ip, id)
	return err
}

func (r *deviceRepo) UpdateStatusAndIP(ctx context.Context, id string, status string, ip string, lastSeen time.Time) error {
	if ip != "" {
		_, err := r.db.ExecContext(ctx, "UPDATE devices SET status = $1, ip_address = $2, last_seen = $3 WHERE id = $4", status, ip, lastSeen, id)
		return err
	}
	_, err := r.db.ExecContext(ctx, "UPDATE devices SET status = $1, last_seen = $2 WHERE id = $3", status, lastSeen, id)
	return err
}

func (r *deviceRepo) UpdateState(ctx context.Context, state *entity.DeviceState) error {
	query := `
	INSERT INTO device_state (device_id, applied_version, model_version, sw_version, cpu_temp, fps, outbox_pending, updated_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	ON CONFLICT(device_id) DO UPDATE SET
		applied_version = EXCLUDED.applied_version,
		model_version = EXCLUDED.model_version,
		sw_version = EXCLUDED.sw_version,
		cpu_temp = EXCLUDED.cpu_temp,
		fps = EXCLUDED.fps,
		outbox_pending = EXCLUDED.outbox_pending,
		updated_at = EXCLUDED.updated_at
	`
	_, err := r.db.ExecContext(ctx, query,
		state.DeviceID, state.AppliedVersion, state.ModelVersion, state.SwVersion, state.CPUTemp, state.FPS, state.OutboxPending, state.UpdatedAt)
	return err
}

func (r *deviceRepo) RecordMetricSample(ctx context.Context, deviceID string, sample *entity.DeviceMetricPoint, minInterval time.Duration) (bool, error) {
	if sample == nil {
		return false, nil
	}

	recordedAt := sample.RecordedAt
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC()
	} else {
		recordedAt = recordedAt.UTC()
	}
	// PostgreSQL TIMESTAMPTZ stores microsecond precision; truncate here so live buffer
	// timestamps match persisted rows when merging.
	recordedAt = recordedAt.Truncate(time.Microsecond)

	cp := *sample
	cp.RecordedAt = recordedAt
	r.liveMu.Lock()
	buf := append(r.liveBuffer[deviceID], &cp)
	if len(buf) > maxLiveMetricPoints {
		buf = buf[len(buf)-maxLiveMetricPoints:]
	}
	r.liveBuffer[deviceID] = buf
	r.liveMu.Unlock()

	cutoff := recordedAt.Add(-minInterval)
	query := `
	INSERT INTO device_metrics_history (device_id, cpu_temp, fps, outbox_pending, recorded_at)
	SELECT $1::varchar(64), $2::double precision, $3::double precision, $4::integer, $5::timestamptz
	WHERE NOT EXISTS (
		SELECT 1 FROM device_metrics_history
		WHERE device_id = $1::varchar(64) AND recorded_at > $6::timestamptz
	)
	`
	res, err := r.db.ExecContext(ctx, query, deviceID, sample.CPUTemp, sample.FPS, sample.OutboxPending, recordedAt, cutoff)
	if err != nil {
		return false, err
	}
	rows, _ := res.RowsAffected()
	return rows > 0, nil
}

func (r *deviceRepo) ListMetrics(ctx context.Context, deviceID string, since time.Time, limit int) ([]*entity.DeviceMetricPoint, error) {
	return r.listMetricsRange(ctx, deviceID, since, nil, limit)
}

func (r *deviceRepo) ListMetricsBetween(ctx context.Context, deviceID string, from, to time.Time, limit int) ([]*entity.DeviceMetricPoint, error) {
	return r.listMetricsRange(ctx, deviceID, from, &to, limit)
}

func (r *deviceRepo) listMetricsRange(ctx context.Context, deviceID string, from time.Time, to *time.Time, limit int) ([]*entity.DeviceMetricPoint, error) {
	if limit <= 0 {
		limit = 2000
	}
	var (
		query string
		args  []any
	)
	if to != nil {
		query = `
		SELECT cpu_temp, fps, outbox_pending, recorded_at
		FROM (
			SELECT cpu_temp, fps, outbox_pending, recorded_at
			FROM device_metrics_history
			WHERE device_id = $1 AND recorded_at >= $2 AND recorded_at < $3
			ORDER BY recorded_at DESC
			LIMIT $4
		) recent
		ORDER BY recorded_at ASC
		`
		args = []any{deviceID, from, *to, limit}
	} else {
		query = `
		SELECT cpu_temp, fps, outbox_pending, recorded_at
		FROM (
			SELECT cpu_temp, fps, outbox_pending, recorded_at
			FROM device_metrics_history
			WHERE device_id = $1 AND recorded_at >= $2
			ORDER BY recorded_at DESC
			LIMIT $3
		) recent
		ORDER BY recorded_at ASC
		`
		args = []any{deviceID, from, limit}
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]*entity.DeviceMetricPoint, 0)
	for rows.Next() {
		var p entity.DeviceMetricPoint
		var cpuTemp, fps sql.NullFloat64
		if err := rows.Scan(&cpuTemp, &fps, &p.OutboxPending, &p.RecordedAt); err != nil {
			return nil, err
		}
		if cpuTemp.Valid {
			p.CPUTemp = &cpuTemp.Float64
		}
		if fps.Valid {
			p.FPS = &fps.Float64
		}
		points = append(points, &p)
	}
	return points, rows.Err()
}

func (r *deviceRepo) ListDailyMetrics(ctx context.Context, deviceID string, since time.Time) ([]*entity.DeviceDailyMetric, error) {
	query := `
	SELECT TO_CHAR(recorded_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD') AS day,
	       COUNT(*),
	       ROUND(AVG(cpu_temp)::numeric, 1)::double precision,
	       ROUND(MAX(cpu_temp)::numeric, 1)::double precision,
	       ROUND(AVG(fps)::numeric, 1)::double precision,
	       ROUND(MIN(fps)::numeric, 1)::double precision
	FROM device_metrics_history
	WHERE device_id = $1 AND recorded_at >= $2
	GROUP BY day
	ORDER BY day ASC
	`
	rows, err := r.db.QueryContext(ctx, query, deviceID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	daily := make([]*entity.DeviceDailyMetric, 0)
	for rows.Next() {
		var d entity.DeviceDailyMetric
		var avgTemp, maxTemp, avgFPS, minFPS sql.NullFloat64
		if err := rows.Scan(&d.Date, &d.Count, &avgTemp, &maxTemp, &avgFPS, &minFPS); err != nil {
			return nil, err
		}
		if avgTemp.Valid {
			d.AvgCPUTemp = &avgTemp.Float64
		}
		if maxTemp.Valid {
			d.MaxCPUTemp = &maxTemp.Float64
		}
		if avgFPS.Valid {
			d.AvgFPS = &avgFPS.Float64
		}
		if minFPS.Valid {
			d.MinFPS = &minFPS.Float64
		}
		daily = append(daily, &d)
	}
	return daily, rows.Err()
}

func (r *deviceRepo) ListLiveMetrics(ctx context.Context, deviceID string) ([]*entity.DeviceMetricPoint, error) {
	r.liveMu.RLock()
	buf := r.liveBuffer[deviceID]
	out := make([]*entity.DeviceMetricPoint, 0, len(buf))
	for _, p := range buf {
		cp := *p
		out = append(out, &cp)
	}
	r.liveMu.RUnlock()
	if len(out) >= maxLiveMetricPoints {
		return out, nil
	}

	dbPoints, err := r.ListMetrics(ctx, deviceID, time.Now().UTC().Add(-1*time.Hour), maxLiveMetricPoints)
	if err != nil {
		if len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
	if len(out) == 0 {
		return dbPoints, nil
	}

	merged := mergeOrderedMetricPoints(dbPoints, out)
	if len(merged) > maxLiveMetricPoints {
		merged = merged[len(merged)-maxLiveMetricPoints:]
	}
	return merged, nil
}

func mergeOrderedMetricPoints(dbPoints, livePoints []*entity.DeviceMetricPoint) []*entity.DeviceMetricPoint {
	merged := make([]*entity.DeviceMetricPoint, 0, len(dbPoints)+len(livePoints))
	i, j := 0, 0
	for i < len(dbPoints) && j < len(livePoints) {
		dbPt := dbPoints[i]
		livePt := livePoints[j]
		if dbPt.RecordedAt.Before(livePt.RecordedAt) {
			merged = append(merged, dbPt)
			i++
		} else if livePt.RecordedAt.Before(dbPt.RecordedAt) {
			merged = append(merged, livePt)
			j++
		} else {
			merged = append(merged, dbPt)
			i++
			j++
		}
	}
	for ; i < len(dbPoints); i++ {
		merged = append(merged, dbPoints[i])
	}
	for ; j < len(livePoints); j++ {
		merged = append(merged, livePoints[j])
	}
	return merged
}

func (r *deviceRepo) PruneMetricsBefore(ctx context.Context, cutoff time.Time) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM device_metrics_history WHERE recorded_at < $1", cutoff)
	return err
}

func (r *deviceRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM devices WHERE id = $1", id)
	return err
}
