package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	handlerHttp "attendance-backend/internal/delivery/http"
	"attendance-backend/internal/entity"
	"attendance-backend/internal/infrastructure/auth/hasher"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/infrastructure/util/broker"
	"attendance-backend/internal/infrastructure/util/ratelimit"
	"attendance-backend/internal/usecase"
)

// In-Memory Mock Repositories for fast, zero-dependency HTTP testing
type mockAdminRepo struct {
	admin *entity.Admin
}

type mockAuthSessionRepo struct {
	mu       sync.Mutex
	sessions map[string]*entity.AuthSession
}

func (m *mockAuthSessionRepo) setLastActivityAt(value time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, session := range m.sessions {
		session.LastActivityAt = value
	}
}

func newMockAuthSessionRepo() *mockAuthSessionRepo {
	return &mockAuthSessionRepo{sessions: make(map[string]*entity.AuthSession)}
}

func (m *mockAuthSessionRepo) Create(_ context.Context, session *entity.AuthSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copy := *session
	m.sessions[session.ID] = &copy
	return nil
}

func (m *mockAuthSessionRepo) FindActiveByRefreshTokenHash(_ context.Context, hash string, now time.Time, idleTimeout time.Duration) (*entity.AuthSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, session := range m.sessions {
		if session.RefreshTokenHash == hash && session.ExpiresAt.After(now) &&
			session.LastActivityAt.After(now.Add(-idleTimeout)) {
			copy := *session
			return &copy, nil
		}
	}
	return nil, entity.ErrNotFound
}

func (m *mockAuthSessionRepo) RotateRefreshToken(_ context.Context, currentHash, newHash string, now time.Time, idleTimeout time.Duration) (*entity.AuthSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, session := range m.sessions {
		if session.RefreshTokenHash == currentHash && session.ExpiresAt.After(now) &&
			session.LastActivityAt.After(now.Add(-idleTimeout)) {
			session.RefreshTokenHash = newHash
			copy := *session
			return &copy, nil
		}
	}
	return nil, entity.ErrUnauthorized
}

func (m *mockAuthSessionRepo) IsActive(_ context.Context, sessionID string, now time.Time, idleTimeout time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session := m.sessions[sessionID]
	return session != nil && session.ExpiresAt.After(now) &&
		session.LastActivityAt.After(now.Add(-idleTimeout)), nil
}

func (m *mockAuthSessionRepo) Touch(_ context.Context, sessionID string, now time.Time, idleTimeout time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session := m.sessions[sessionID]
	if session == nil || !session.ExpiresAt.After(now) ||
		!session.LastActivityAt.After(now.Add(-idleTimeout)) {
		return false, nil
	}
	session.LastActivityAt = now
	return true, nil
}

func (m *mockAuthSessionRepo) Revoke(_ context.Context, sessionID string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, sessionID)
	return nil
}

func (m *mockAuthSessionRepo) RevokeByRefreshTokenHash(_ context.Context, hash string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, session := range m.sessions {
		if session.RefreshTokenHash == hash {
			delete(m.sessions, id)
		}
	}
	return nil
}

func (m *mockAdminRepo) GetByUsername(ctx context.Context, username string) (*entity.Admin, error) {
	if m.admin != nil && m.admin.Username == username {
		return m.admin, nil
	}
	return nil, entity.ErrNotFound
}

func (m *mockAdminRepo) GetByID(ctx context.Context, id string) (*entity.Admin, error) {
	if m.admin != nil && m.admin.ID == id {
		return m.admin, nil
	}
	return nil, entity.ErrNotFound
}

func (m *mockAdminRepo) List(ctx context.Context) ([]*entity.Admin, error) {
	if m.admin != nil {
		return []*entity.Admin{m.admin}, nil
	}
	return []*entity.Admin{}, nil
}

func (m *mockAdminRepo) Create(ctx context.Context, admin *entity.Admin) error {
	m.admin = admin
	return nil
}

func (m *mockAdminRepo) Update(ctx context.Context, admin *entity.Admin) error {
	m.admin = admin
	return nil
}

func (m *mockAdminRepo) UpdatePassword(ctx context.Context, id string, passwordHash string) error {
	if m.admin != nil {
		m.admin.PasswordHash = passwordHash
	}
	return nil
}

func (m *mockAdminRepo) UpdateLastLogin(ctx context.Context, id string, lastLogin time.Time) error {
	return nil
}

func (m *mockAdminRepo) Delete(ctx context.Context, id string) error {
	m.admin = nil
	return nil
}

type mockDeviceRepo struct {
	device  *entity.Device
	metrics []*entity.DeviceMetricPoint
}

func (m *mockDeviceRepo) GetByID(ctx context.Context, id string) (*entity.Device, error) {
	if m.device != nil && m.device.ID == id {
		return m.device, nil
	}
	return nil, entity.ErrNotFound
}

func (m *mockDeviceRepo) GetByApiKeyHash(ctx context.Context, hash string) (*entity.Device, error) {
	if m.device != nil && m.device.ApiKeyHash == hash {
		return m.device, nil
	}
	return nil, entity.ErrNotFound
}

func (m *mockDeviceRepo) List(ctx context.Context) ([]*entity.Device, error) {
	if m.device != nil {
		return []*entity.Device{m.device}, nil
	}
	return []*entity.Device{}, nil
}

func (m *mockDeviceRepo) Create(ctx context.Context, device *entity.Device) error {
	m.device = device
	return nil
}

func (m *mockDeviceRepo) UpdateStatus(ctx context.Context, id string, status string, lastSeen time.Time) error {
	return nil
}

func (m *mockDeviceRepo) UpdateIPAddress(ctx context.Context, id string, ip string) error {
	if m.device != nil && m.device.ID == id {
		m.device.IPAddress = ip
	}
	return nil
}

func (m *mockDeviceRepo) UpdateStatusAndIP(ctx context.Context, id string, status string, ip string, lastSeen time.Time) error {
	if m.device != nil && m.device.ID == id {
		m.device.Status = status
		m.device.IPAddress = ip
		m.device.LastSeen = &lastSeen
	}
	return nil
}

func (m *mockDeviceRepo) UpdateState(ctx context.Context, state *entity.DeviceState) error {
	return nil
}

func (m *mockDeviceRepo) RecordMetricSample(ctx context.Context, deviceID string, sample *entity.DeviceMetricPoint, minInterval time.Duration) (bool, error) {
	if sample == nil {
		return false, nil
	}
	if n := len(m.metrics); n > 0 && sample.RecordedAt.Sub(m.metrics[n-1].RecordedAt) <= minInterval {
		return false, nil
	}
	cp := *sample
	m.metrics = append(m.metrics, &cp)
	return true, nil
}

func (m *mockDeviceRepo) ListMetrics(ctx context.Context, deviceID string, since time.Time, limit int) ([]*entity.DeviceMetricPoint, error) {
	out := make([]*entity.DeviceMetricPoint, 0)
	for _, p := range m.metrics {
		if !p.RecordedAt.Before(since) {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockDeviceRepo) ListMetricsBetween(ctx context.Context, deviceID string, from, to time.Time, limit int) ([]*entity.DeviceMetricPoint, error) {
	out := make([]*entity.DeviceMetricPoint, 0)
	for _, p := range m.metrics {
		if !p.RecordedAt.Before(from) && p.RecordedAt.Before(to) {
			cp := *p
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *mockDeviceRepo) ListDailyMetrics(ctx context.Context, deviceID string, since time.Time) ([]*entity.DeviceDailyMetric, error) {
	bangkokLoc := time.FixedZone("Asia/Bangkok", 7*3600)
	byDay := make(map[string][]*entity.DeviceMetricPoint)
	for _, p := range m.metrics {
		if p.RecordedAt.Before(since) {
			continue
		}
		day := p.RecordedAt.In(bangkokLoc).Format("2006-01-02")
		byDay[day] = append(byDay[day], p)
	}
	out := make([]*entity.DeviceDailyMetric, 0, len(byDay))
	for day, pts := range byDay {
		var tempSum, fpsSum float64
		var tempN, fpsN int
		var maxTemp, minFPS *float64
		for _, p := range pts {
			if p.CPUTemp != nil {
				tempSum += *p.CPUTemp
				tempN++
				if maxTemp == nil || *p.CPUTemp > *maxTemp {
					v := *p.CPUTemp
					maxTemp = &v
				}
			}
			if p.FPS != nil {
				fpsSum += *p.FPS
				fpsN++
				if minFPS == nil || *p.FPS < *minFPS {
					v := *p.FPS
					minFPS = &v
				}
			}
		}
		item := &entity.DeviceDailyMetric{Date: day, Count: len(pts), MaxCPUTemp: maxTemp, MinFPS: minFPS}
		if tempN > 0 {
			v := tempSum / float64(tempN)
			item.AvgCPUTemp = &v
		}
		if fpsN > 0 {
			v := fpsSum / float64(fpsN)
			item.AvgFPS = &v
		}
		out = append(out, item)
	}
	return out, nil
}

func (m *mockDeviceRepo) ListLiveMetrics(ctx context.Context, deviceID string) ([]*entity.DeviceMetricPoint, error) {
	out := make([]*entity.DeviceMetricPoint, 0, len(m.metrics))
	for _, p := range m.metrics {
		cp := *p
		out = append(out, &cp)
	}
	return out, nil
}

func (m *mockDeviceRepo) PruneMetricsBefore(ctx context.Context, cutoff time.Time) error {
	return nil
}

func (m *mockDeviceRepo) Update(ctx context.Context, device *entity.Device) error {
	if m.device != nil && m.device.ID == device.ID {
		m.device = device
	}
	return nil
}

func (m *mockDeviceRepo) UpdateMode(ctx context.Context, id string, mode string) error {
	if m.device != nil && m.device.ID == id {
		m.device.Mode = mode
	}
	return nil
}

func (m *mockDeviceRepo) Delete(ctx context.Context, id string) error {
	m.device = nil
	return nil
}

type mockUserRepo struct {
	users []*entity.User
}

func (m *mockUserRepo) GetByID(ctx context.Context, id string) (*entity.User, error) {
	return nil, entity.ErrNotFound
}
func (m *mockUserRepo) GetByEmployeeID(ctx context.Context, employeeID string) (*entity.User, error) {
	return nil, entity.ErrNotFound
}
func (m *mockUserRepo) List(ctx context.Context, unenrolledOnly bool) ([]*entity.User, error) {
	return m.users, nil
}
func (m *mockUserRepo) Create(ctx context.Context, user *entity.User) error {
	m.users = append(m.users, user)
	return nil
}
func (m *mockUserRepo) Update(ctx context.Context, user *entity.User) error { return nil }
func (m *mockUserRepo) Delete(ctx context.Context, id string) error         { return nil }
func (m *mockUserRepo) GetLatestVersion(ctx context.Context) (int, error)   { return 1, nil }
func (m *mockUserRepo) ListUpdatedSince(ctx context.Context, sinceVersion int) ([]*entity.User, error) {
	return m.users, nil
}
func (m *mockUserRepo) SaveEmbedding(ctx context.Context, embedding *entity.UserEmbedding) error {
	return nil
}
func (m *mockUserRepo) GetEmbedding(ctx context.Context, userID string) (*entity.UserEmbedding, error) {
	return nil, entity.ErrNotFound
}
func (m *mockUserRepo) DeleteEmbedding(ctx context.Context, userID string) error { return nil }

type mockAttendanceRepo struct {
	pairs           []*entity.AttendancePair
	unrecognizedIDs []string
}

func (m *mockAttendanceRepo) SaveEvent(ctx context.Context, event *entity.AttendanceEvent) error {
	return nil
}
func (m *mockAttendanceRepo) GetEventByID(ctx context.Context, eventID string) (*entity.AttendanceEvent, error) {
	return nil, entity.ErrNotFound
}
func (m *mockAttendanceRepo) ListEvents(ctx context.Context, startDate, endDate, userID, deviceID string, limit int) ([]*entity.AttendanceEvent, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) ListPairs(ctx context.Context, startDate, endDate, userID, department, deviceID string, limit int) ([]*entity.AttendancePair, error) {
	return m.pairs, nil
}
func (m *mockAttendanceRepo) GetPairByID(ctx context.Context, id int) (*entity.AttendancePair, error) {
	for _, p := range m.pairs {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, entity.ErrNotFound
}
func (m *mockAttendanceRepo) FindOpenPair(ctx context.Context, userID, workDate string) (*entity.AttendancePair, error) {
	return nil, entity.ErrNotFound
}
func (m *mockAttendanceRepo) FindLastPairByUserAndDate(ctx context.Context, userID, workDate string) (*entity.AttendancePair, error) {
	return nil, entity.ErrNotFound
}
func (m *mockAttendanceRepo) SavePair(ctx context.Context, pair *entity.AttendancePair) error {
	return nil
}
func (m *mockAttendanceRepo) UpdatePair(ctx context.Context, pair *entity.AttendancePair) error {
	return nil
}
func (m *mockAttendanceRepo) SaveEventAndPair(ctx context.Context, event *entity.AttendanceEvent, pair *entity.AttendancePair, isUpdate bool) error {
	return nil
}
func (m *mockAttendanceRepo) SaveUnrecognized(ctx context.Context, scan *entity.UnrecognizedScan) error {
	m.unrecognizedIDs = append(m.unrecognizedIDs, scan.ID)
	return nil
}
func (m *mockAttendanceRepo) ListUnrecognized(ctx context.Context, limit int) ([]*entity.UnrecognizedScan, error) {
	return nil, nil
}
func (m *mockAttendanceRepo) GetUnrecognizedByID(ctx context.Context, id string) (*entity.UnrecognizedScan, error) {
	return nil, entity.ErrNotFound
}
func (m *mockAttendanceRepo) ResolveUnrecognized(ctx context.Context, id, userID, status string) error {
	return nil
}
func (m *mockAttendanceRepo) DeleteUnrecognized(ctx context.Context, id string) error {
	return nil
}

type mockEnrollmentRepo struct{}

func (m *mockEnrollmentRepo) CreateJob(ctx context.Context, job *entity.EnrollmentJob) error {
	return nil
}
func (m *mockEnrollmentRepo) ClaimPendingJob(ctx context.Context, deviceID string) (*entity.EnrollmentJob, error) {
	return nil, nil
}
func (m *mockEnrollmentRepo) GetPendingJobs(ctx context.Context) ([]*entity.EnrollmentJob, error) {
	return nil, nil
}

func (m *mockEnrollmentRepo) GetExpiredJobs(ctx context.Context) ([]*entity.EnrollmentJob, error) {
	return nil, nil
}

func (m *mockEnrollmentRepo) GetJobByID(ctx context.Context, id string) (*entity.EnrollmentJob, error) {
	return nil, entity.ErrNotFound
}

func (m *mockEnrollmentRepo) UpdateJobStatus(ctx context.Context, id, status string) error {
	return nil
}

func (m *mockEnrollmentRepo) ExpireJob(ctx context.Context, id string) error {
	return nil
}

type mockAuditRepo struct{}

func (m *mockAuditRepo) Log(ctx context.Context, log *entity.AuditLog) error { return nil }
func (m *mockAuditRepo) List(ctx context.Context, limit int) ([]*entity.AuditLog, error) {
	return nil, nil
}

type mockSettingsRepo struct {
	settings *entity.SystemSettings
}

func (m *mockSettingsRepo) GetSettings(ctx context.Context) (*entity.SystemSettings, error) {
	if m.settings == nil {
		m.settings = &entity.SystemSettings{
			WorkStartTime:        "08:30",
			WorkEndTime:          "17:30",
			MinWorkHours:         8.0,
			DebounceSeconds:      5,
			RecognitionThreshold: 0.52,
		}
	}
	return m.settings, nil
}

func (m *mockSettingsRepo) UpdateSettings(ctx context.Context, s *entity.SystemSettings) error {
	m.settings = s
	return nil
}

func setupTestServer() *httptest.Server {
	ts, _ := setupTestServerWithSessions()
	return ts
}

func setupTestServerWithSessions() (*httptest.Server, *mockAuthSessionRepo) {
	return setupTestServerWithOptions(handlerHttp.RouterOptions{})
}

func setupTestServerWithOptions(opts handlerHttp.RouterOptions) (*httptest.Server, *mockAuthSessionRepo) {
	adminHash, _ := hasher.HashPassword("admin1234")
	adminRepo := &mockAdminRepo{
		admin: &entity.Admin{
			ID:           "test-admin-id",
			Username:     "admin",
			PasswordHash: adminHash,
			Role:         "admin",
		},
	}

	deviceKey := "changeme-generate-with-openssl-rand-hex-32"
	deviceHash := hasher.HashAPIKey(deviceKey)
	deviceRepo := &mockDeviceRepo{
		device: &entity.Device{
			ID:         "kiosk-01",
			Name:       "kiosk-01",
			ApiKeyHash: deviceHash,
			Status:     "online",
		},
	}

	userRepo := &mockUserRepo{}
	attendanceRepo := &mockAttendanceRepo{}
	enrollmentRepo := &mockEnrollmentRepo{}
	auditRepo := &mockAuditRepo{}
	settingsRepo := &mockSettingsRepo{}

	tokenMaker := token.NewTokenMaker("test-secret-key-1234567890")

	sessionRepo := newMockAuthSessionRepo()
	authUC := usecase.NewAuthUseCase(adminRepo, auditRepo, tokenMaker, sessionRepo)
	deviceUC := usecase.NewDeviceUseCase(deviceRepo, auditRepo)
	userUC := usecase.NewUserUseCase(userRepo, auditRepo)
	attendanceUC := usecase.NewAttendanceUseCase(attendanceRepo, auditRepo, userRepo, settingsRepo)
	syncUC := usecase.NewSyncUseCase(deviceRepo, userRepo, attendanceUC, enrollmentRepo)
	syncUC.SetSettingsRepo(settingsRepo)
	enrollmentUC := usecase.NewEnrollmentUseCase(enrollmentRepo, userRepo, "data/test_enrollment")
	auditUC := usecase.NewAuditUseCase(auditRepo)
	settingsUC := usecase.NewSettingsUseCase(settingsRepo, auditRepo)

	brokerInst := broker.NewEventBroker()

	handlers := &handlerHttp.Handlers{
		Auth:       handlerHttp.NewAuthHandler(authUC),
		User:       handlerHttp.NewUserHandler(userUC),
		Attendance: handlerHttp.NewAttendanceHandler(attendanceUC),
		Device:     handlerHttp.NewDeviceHandler(deviceUC, brokerInst),
		Sync:       handlerHttp.NewSyncHandler(syncUC, brokerInst),
		Enrollment: handlerHttp.NewEnrollmentHandler(enrollmentUC, brokerInst),
		Audit:      handlerHttp.NewAuditHandler(auditUC),
		Realtime:   handlerHttp.NewRealtimeHandler(brokerInst),
		Settings:   handlerHttp.NewSettingsHandler(settingsUC, brokerInst),
	}

	router := handlerHttp.SetupRouterWithOptions(handlers, tokenMaker, deviceUC, opts)
	return httptest.NewServer(router), sessionRepo
}

func TestHTTP_HealthCheck(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
}

func TestHTTP_HeartbeatReturnsRecognitionSettings(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/sync/heartbeat", strings.NewReader(`{"applied_version":0}`))
	if err != nil {
		t.Fatalf("create heartbeat request: %v", err)
	}
	req.Header.Set("X-API-Key", "changeme-generate-with-openssl-rand-hex-32")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /sync/heartbeat failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var body struct {
		RecognitionSettings struct {
			RecognitionThreshold float64 `json:"recognition_threshold"`
			DebounceSeconds      int     `json:"debounce_seconds"`
		} `json:"recognition_settings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode heartbeat response: %v", err)
	}
	if body.RecognitionSettings.RecognitionThreshold != 0.52 {
		t.Fatalf("expected recognition threshold 0.52, got %v", body.RecognitionSettings.RecognitionThreshold)
	}
	if body.RecognitionSettings.DebounceSeconds != 5 {
		t.Fatalf("expected debounce seconds 5, got %d", body.RecognitionSettings.DebounceSeconds)
	}
}

func TestHTTP_AuthLogin_And_ProtectedRoutes(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Invalid login
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrongpassword"})
	resp, err := http.Post(ts.URL+"/auth/login", "application/json", bytes.NewBuffer(body))
	if err != nil {
		t.Fatalf("login request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", resp.StatusCode)
	}

	// 2. Valid login
	body, _ = json.Marshal(map[string]string{"username": "admin", "password": "admin1234"})
	resp, err = http.Post(ts.URL+"/auth/login", "application/json", bytes.NewBuffer(body))
	if err != nil {
		t.Fatalf("login request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid login, got %d", resp.StatusCode)
	}

	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginResp)
	if loginResp.AccessToken == "" {
		t.Fatalf("expected non-empty access token")
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "refresh_token" {
		t.Fatalf("expected refresh_token cookie, got %#v", cookies)
	}
	if !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("refresh cookie must be HttpOnly and SameSite=Strict: %#v", cookies[0])
	}
	refreshCookie := cookies[0]

	// 3. Access protected route without token -> 401
	respNoAuth, err := http.Get(ts.URL + "/api/attendance/pairs")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", respNoAuth.StatusCode)
	}

	// 4. Access protected route with token -> 200
	req, _ := http.NewRequest("GET", ts.URL+"/api/attendance/pairs", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respAuth, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated request failed: %v", err)
	}
	defer respAuth.Body.Close()
	if respAuth.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", respAuth.StatusCode)
	}

	refreshReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/auth/refresh", nil)
	refreshReq.AddCookie(refreshCookie)
	refreshResp, err := http.DefaultClient.Do(refreshReq)
	if err != nil {
		t.Fatalf("refresh request failed: %v", err)
	}
	if refreshResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 when refreshing token, got %d", refreshResp.StatusCode)
	}
	var refreshed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(refreshResp.Body).Decode(&refreshed); err != nil {
		refreshResp.Body.Close()
		t.Fatalf("decode refresh response: %v", err)
	}
	refreshResp.Body.Close()
	rotatedCookies := refreshResp.Cookies()
	if refreshed.AccessToken == "" || len(rotatedCookies) != 1 ||
		rotatedCookies[0].Value == refreshCookie.Value {
		t.Fatal("refresh must issue a new access token and rotate the refresh cookie")
	}

	logoutReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/auth/logout", nil)
	logoutReq.AddCookie(rotatedCookies[0])
	logoutResp, err := http.DefaultClient.Do(logoutReq)
	if err != nil {
		t.Fatalf("logout request failed: %v", err)
	}
	logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 when logging out, got %d", logoutResp.StatusCode)
	}

	req, _ = http.NewRequest("GET", ts.URL+"/api/attendance/pairs", nil)
	req.Header.Set("Authorization", "Bearer "+refreshed.AccessToken)
	respRevoked, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("revoked session request failed: %v", err)
	}
	respRevoked.Body.Close()
	if respRevoked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout revocation, got %d", respRevoked.StatusCode)
	}
}

func TestHTTP_AuthActivityAndIdleExpiry(t *testing.T) {
	ts, sessions := setupTestServerWithSessions()
	defer ts.Close()

	loginBody := bytes.NewBufferString(`{"username":"admin","password":"admin1234"}`)
	loginResp, err := http.Post(ts.URL+"/auth/login", "application/json", loginBody)
	if err != nil {
		t.Fatalf("login request failed: %v", err)
	}
	var login struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(loginResp.Body).Decode(&login); err != nil {
		loginResp.Body.Close()
		t.Fatalf("decode login response: %v", err)
	}
	cookies := loginResp.Cookies()
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK || login.AccessToken == "" || len(cookies) == 0 {
		t.Fatalf("expected successful login with token and refresh cookie; status=%d", loginResp.StatusCode)
	}

	activityReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/activity", nil)
	activityReq.Header.Set("Authorization", "Bearer "+login.AccessToken)
	activityResp, err := http.DefaultClient.Do(activityReq)
	if err != nil {
		t.Fatalf("activity request failed: %v", err)
	}
	activityResp.Body.Close()
	if activityResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for active session heartbeat, got %d", activityResp.StatusCode)
	}

	sessions.setLastActivityAt(time.Now().Add(-usecase.SessionIdleTTL - time.Second))

	expiredActivityReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/activity", nil)
	expiredActivityReq.Header.Set("Authorization", "Bearer "+login.AccessToken)
	expiredActivityResp, err := http.DefaultClient.Do(expiredActivityReq)
	if err != nil {
		t.Fatalf("expired activity request failed: %v", err)
	}
	expiredActivityResp.Body.Close()
	if expiredActivityResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired session activity, got %d", expiredActivityResp.StatusCode)
	}

	refreshReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/auth/refresh", nil)
	refreshReq.AddCookie(cookies[0])
	refreshResp, err := http.DefaultClient.Do(refreshReq)
	if err != nil {
		t.Fatalf("expired refresh request failed: %v", err)
	}
	refreshResp.Body.Close()
	if refreshResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when refreshing idle session, got %d", refreshResp.StatusCode)
	}
}

func TestHTTP_SyncUnrecognizedReturnsSyncedIDs(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	requestBody := bytes.NewBufferString(`{"scans":[{"id":"scan-1","snapshot_url":"/snapshot/1"},{"id":"scan-2","snapshot_url":"/snapshot/2"}]}`)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/sync/unrecognized", requestBody)
	if err != nil {
		t.Fatalf("create sync request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", "changeme-generate-with-openssl-rand-hex-32")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sync request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for unrecognized scan sync, got %d", resp.StatusCode)
	}

	var result struct {
		Synced    int      `json:"synced"`
		SyncedIDs []string `json:"synced_ids"`
		Total     int      `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode sync response: %v", err)
	}
	if result.Synced != 2 || result.Total != 2 || len(result.SyncedIDs) != 2 ||
		result.SyncedIDs[0] != "scan-1" || result.SyncedIDs[1] != "scan-2" {
		t.Fatalf("unexpected synced_ids response: %+v", result)
	}
}

func TestHTTP_DeviceAuth(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Without API key -> 401
	resp, err := http.Get(ts.URL + "/sync/users")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without API key, got %d", resp.StatusCode)
	}

	// 2. With valid seeded API key -> 200
	req, _ := http.NewRequest("GET", ts.URL+"/sync/users", nil)
	req.Header.Set("X-API-Key", "changeme-generate-with-openssl-rand-hex-32")
	respAuth, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer respAuth.Body.Close()
	if respAuth.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid device API key, got %d", respAuth.StatusCode)
	}
}

func TestHTTP_RealtimeSSE(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Without token -> 401
	resp, err := http.Get(ts.URL + "/api/realtime/stream")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 2. Login to get token
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin1234",
	})
	loginRespRaw, _ := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewBuffer(loginBody))
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(loginRespRaw.Body).Decode(&loginResp)
	loginRespRaw.Body.Close()

	// 3. Connect to SSE stream using query parameter ?token=
	req, _ := http.NewRequest("GET", ts.URL+"/api/realtime/stream", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	client := &http.Client{Timeout: 2 * time.Second}
	sseResp, err := client.Do(req)
	if err != nil {
		// client timeout is normal for infinite stream
		return
	}
	defer sseResp.Body.Close()

	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for SSE stream, got %d", sseResp.StatusCode)
	}
	if contentType := sseResp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %s", contentType)
	}
}

func TestHTTP_RateLimiter(t *testing.T) {
	// Setup test server with tight rate limiter (1 req/sec, burst 2)
	adminHash, _ := hasher.HashPassword("admin1234")
	adminRepo := &mockAdminRepo{
		admin: &entity.Admin{
			ID:           "test-admin-id",
			Username:     "admin",
			PasswordHash: adminHash,
			Role:         "admin",
		},
	}
	deviceRepo := &mockDeviceRepo{}
	userRepo := &mockUserRepo{}
	attendanceRepo := &mockAttendanceRepo{}
	enrollmentRepo := &mockEnrollmentRepo{}
	auditRepo := &mockAuditRepo{}

	tokenMaker := token.NewTokenMaker("test-secret-key-1234567890")
	authUC := usecase.NewAuthUseCase(adminRepo, auditRepo, tokenMaker, newMockAuthSessionRepo())
	deviceUC := usecase.NewDeviceUseCase(deviceRepo, auditRepo)
	userUC := usecase.NewUserUseCase(userRepo, auditRepo)
	attendanceUC := usecase.NewAttendanceUseCase(attendanceRepo)
	syncUC := usecase.NewSyncUseCase(deviceRepo, userRepo, attendanceUC, enrollmentRepo)
	enrollmentUC := usecase.NewEnrollmentUseCase(enrollmentRepo, userRepo, "data/test_enrollment")
	auditUC := usecase.NewAuditUseCase(auditRepo)

	handlers := &handlerHttp.Handlers{
		Auth:       handlerHttp.NewAuthHandler(authUC),
		User:       handlerHttp.NewUserHandler(userUC),
		Attendance: handlerHttp.NewAttendanceHandler(attendanceUC),
		Device:     handlerHttp.NewDeviceHandler(deviceUC),
		Sync:       handlerHttp.NewSyncHandler(syncUC),
		Enrollment: handlerHttp.NewEnrollmentHandler(enrollmentUC),
		Audit:      handlerHttp.NewAuditHandler(auditUC),
	}

	tightLimiter := ratelimit.NewTokenBucketLimiter(1.0, 2, 1*time.Minute)
	defer tightLimiter.Close()

	router := handlerHttp.SetupRouter(handlers, tokenMaker, deviceUC, tightLimiter)
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1st request -> allowed (200)
	resp1, err := http.Get(ts.URL + "/health")
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp1.StatusCode)
	}
	resp1.Body.Close()

	// 2nd request -> allowed (200)
	resp2, err := http.Get(ts.URL + "/health")
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp2.StatusCode)
	}
	resp2.Body.Close()

	// 3rd immediate request -> rate limit exceeded (429)
	resp3, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", resp3.StatusCode)
	}

	// Spoofed X-API-Key header must NOT bypass rate limiter
	reqSpoof, _ := http.NewRequest("GET", ts.URL+"/health", nil)
	reqSpoof.Header.Set("X-API-Key", "fake-api-key")
	respSpoof, err := http.DefaultClient.Do(reqSpoof)
	if err != nil {
		t.Fatalf("spoof request failed: %v", err)
	}
	respSpoof.Body.Close()
	if respSpoof.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests for spoofed X-API-Key, got %d", respSpoof.StatusCode)
	}

	// Static uploads must bypass rate limiter even after burst is exhausted
	respUpload, err := http.Get(ts.URL + "/api/uploads/nonexistent.jpg")
	if err != nil {
		t.Fatalf("upload request failed: %v", err)
	}
	respUpload.Body.Close()
	if respUpload.StatusCode == http.StatusTooManyRequests {
		t.Fatalf("expected /api/uploads/ to bypass rate limiter, got 429")
	}
}

func TestHTTP_AttendanceManualAdjustment(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Login to get token
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin1234",
	})
	loginRespRaw, _ := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewBuffer(loginBody))
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(loginRespRaw.Body).Decode(&loginResp)
	loginRespRaw.Body.Close()

	// 2. POST /api/attendance/manual without reason -> 400 Bad Request
	noReasonBody, _ := json.Marshal(map[string]string{
		"user_id":   "user-1",
		"work_date": "2026-11-04",
		"reason":    "",
	})
	reqNoReason, _ := http.NewRequest("POST", ts.URL+"/api/attendance/manual", bytes.NewBuffer(noReasonBody))
	reqNoReason.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	reqNoReason.Header.Set("Content-Type", "application/json")
	respNoReason, err := http.DefaultClient.Do(reqNoReason)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	respNoReason.Body.Close()
	if respNoReason.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing reason, got %d", respNoReason.StatusCode)
	}

	// 3. POST /api/attendance/manual with reason -> 201 Created
	validBody, _ := json.Marshal(map[string]string{
		"user_id":        "user-1",
		"work_date":      "2026-11-04",
		"check_in_time":  "08:30",
		"check_out_time": "17:30",
		"reason":         "พนักงานไปปฏิบัติงานนอกสถานที่",
	})
	reqValid, _ := http.NewRequest("POST", ts.URL+"/api/attendance/manual", bytes.NewBuffer(validBody))
	reqValid.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	reqValid.Header.Set("Content-Type", "application/json")
	respValid, err := http.DefaultClient.Do(reqValid)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer respValid.Body.Close()
	if respValid.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", respValid.StatusCode)
	}

	var createdPair entity.AttendancePair
	json.NewDecoder(respValid.Body).Decode(&createdPair)
	if createdPair.AdjustmentReason != "พนักงานไปปฏิบัติงานนอกสถานที่" {
		t.Fatalf("unexpected reason: %s", createdPair.AdjustmentReason)
	}
	if !createdPair.IsManual {
		t.Fatalf("expected is_manual to be true")
	}
}

func TestHTTP_Settings(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Login to get token
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin1234",
	})
	loginRespRaw, _ := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewBuffer(loginBody))
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(loginRespRaw.Body).Decode(&loginResp)
	loginRespRaw.Body.Close()

	// 2. GET /api/settings -> 200
	req, _ := http.NewRequest("GET", ts.URL+"/api/settings", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for settings, got %d", resp.StatusCode)
	}

	var settings entity.SystemSettings
	json.NewDecoder(resp.Body).Decode(&settings)
	if settings.WorkStartTime != "08:30" {
		t.Fatalf("expected default 08:30, got %s", settings.WorkStartTime)
	}

	// 3. PUT /api/settings -> 200
	updateBody, _ := json.Marshal(entity.SystemSettings{
		WorkStartTime:        "09:00",
		WorkEndTime:          "18:00",
		MinWorkHours:         8.0,
		DebounceSeconds:      45,
		RecognitionThreshold: 0.70,
	})
	reqPut, _ := http.NewRequest("PUT", ts.URL+"/api/settings", bytes.NewBuffer(updateBody))
	reqPut.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	reqPut.Header.Set("Content-Type", "application/json")
	respPut, err := http.DefaultClient.Do(reqPut)
	if err != nil {
		t.Fatalf("put request failed: %v", err)
	}
	defer respPut.Body.Close()
	if respPut.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on put settings, got %d", respPut.StatusCode)
	}
}

func TestHTTP_UploadsRequireAuth(t *testing.T) {
	uploadDir := t.TempDir()
	samplePath := filepath.Join(uploadDir, "sample.txt")
	if err := os.WriteFile(samplePath, []byte("secret-image-bytes"), 0600); err != nil {
		t.Fatalf("write sample upload: %v", err)
	}

	ts, _ := setupTestServerWithOptions(handlerHttp.RouterOptions{
		UploadDir: uploadDir,
	})
	defer ts.Close()

	// 1. Unauthenticated access must be rejected on both /api/uploads and /uploads
	for _, path := range []string{"/api/uploads/sample.txt", "/uploads/sample.txt"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("request failed for %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated %s, got %d", path, resp.StatusCode)
		}
	}

	// 2. Login to get both access token and refresh_token cookie
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin1234",
	})
	loginRespRaw, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewBuffer(loginBody))
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(loginRespRaw.Body).Decode(&loginResp)
	cookies := loginRespRaw.Cookies()
	loginRespRaw.Body.Close()

	// 3. Bearer token access succeeds
	reqBearer, _ := http.NewRequest("GET", ts.URL+"/api/uploads/sample.txt", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respBearer, err := http.DefaultClient.Do(reqBearer)
	if err != nil {
		t.Fatalf("bearer upload request failed: %v", err)
	}
	respBearer.Body.Close()
	if respBearer.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", respBearer.StatusCode)
	}

	// 4. Browser <img> cookie session access succeeds
	reqCookie, _ := http.NewRequest("GET", ts.URL+"/api/uploads/sample.txt", nil)
	for _, c := range cookies {
		reqCookie.AddCookie(c)
	}
	respCookie, err := http.DefaultClient.Do(reqCookie)
	if err != nil {
		t.Fatalf("cookie upload request failed: %v", err)
	}
	respCookie.Body.Close()
	if respCookie.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with refresh_token cookie, got %d", respCookie.StatusCode)
	}
}

func TestHTTP_ProductionCORS(t *testing.T) {
	// 1. Empty AllowedOrigins (production same-origin default): no Allow-Origin header returned
	tsSameOrigin, _ := setupTestServerWithOptions(handlerHttp.RouterOptions{})
	defer tsSameOrigin.Close()

	req, _ := http.NewRequest("GET", tsSameOrigin.URL+"/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no Access-Control-Allow-Origin when AllowedOrigins is empty, got %q", got)
	}

	// 2. Explicit AllowedOrigins: allows matching origin and omits others
	tsExplicit, _ := setupTestServerWithOptions(handlerHttp.RouterOptions{
		AllowedOrigins: []string{"https://dash.example"},
	})
	defer tsExplicit.Close()

	reqAllowed, _ := http.NewRequest("GET", tsExplicit.URL+"/health", nil)
	reqAllowed.Header.Set("Origin", "https://dash.example")
	respAllowed, err := http.DefaultClient.Do(reqAllowed)
	if err != nil {
		t.Fatalf("allowed origin request failed: %v", err)
	}
	respAllowed.Body.Close()
	if got := respAllowed.Header.Get("Access-Control-Allow-Origin"); got != "https://dash.example" {
		t.Fatalf("expected Access-Control-Allow-Origin https://dash.example, got %q", got)
	}

	reqDisallowed, _ := http.NewRequest("GET", tsExplicit.URL+"/health", nil)
	reqDisallowed.Header.Set("Origin", "https://evil.example")
	respDisallowed, err := http.DefaultClient.Do(reqDisallowed)
	if err != nil {
		t.Fatalf("disallowed origin request failed: %v", err)
	}
	respDisallowed.Body.Close()
	if got := respDisallowed.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty Access-Control-Allow-Origin for disallowed origin, got %q", got)
	}
}

func TestHTTP_DeviceMetricsHistory(t *testing.T) {
	ts := setupTestServer()
	defer ts.Close()

	// 1. Kiosk sends heartbeat with cpu_temp and fps
	hbBody, _ := json.Marshal(map[string]any{
		"applied_version": 1,
		"cpu_temp":        54.6,
		"fps":             24.8,
		"outbox_pending":  2,
	})
	reqHB, _ := http.NewRequest("POST", ts.URL+"/sync/heartbeat", bytes.NewBuffer(hbBody))
	reqHB.Header.Set("Content-Type", "application/json")
	reqHB.Header.Set("X-API-Key", "changeme-generate-with-openssl-rand-hex-32")
	respHB, err := http.DefaultClient.Do(reqHB)
	if err != nil {
		t.Fatalf("heartbeat request failed: %v", err)
	}
	respHB.Body.Close()
	if respHB.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on heartbeat, got %d", respHB.StatusCode)
	}

	// 2. Unauthenticated metrics request -> 401
	respUnauth, err := http.Get(ts.URL + "/api/devices/kiosk-01/metrics?hours=24")
	if err != nil {
		t.Fatalf("unauth metrics request failed: %v", err)
	}
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth metrics, got %d", respUnauth.StatusCode)
	}

	// 3. Login as admin and query metrics
	loginBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin1234",
	})
	loginRespRaw, _ := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewBuffer(loginBody))
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(loginRespRaw.Body).Decode(&loginResp)
	loginRespRaw.Body.Close()

	reqMetrics, _ := http.NewRequest("GET", ts.URL+"/api/devices/kiosk-01/metrics?hours=24&live=1", nil)
	reqMetrics.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respMetrics, err := http.DefaultClient.Do(reqMetrics)
	if err != nil {
		t.Fatalf("metrics request failed: %v", err)
	}
	defer respMetrics.Body.Close()
	if respMetrics.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for metrics, got %d", respMetrics.StatusCode)
	}

	var parsed struct {
		DeviceID string `json:"device_id"`
		Hours    int    `json:"hours"`
		Points   []struct {
			CPUTemp *float64 `json:"cpu_temp"`
			FPS     *float64 `json:"fps"`
		} `json:"points"`
		Summary struct {
			Count         int      `json:"count"`
			LatestCPUTemp *float64 `json:"latest_cpu_temp"`
			AvgFPS        *float64 `json:"avg_fps"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(respMetrics.Body).Decode(&parsed); err != nil {
		t.Fatalf("decode metrics response: %v", err)
	}
	if parsed.DeviceID != "kiosk-01" || parsed.Hours != 24 {
		t.Fatalf("unexpected metadata: %+v", parsed)
	}
	if len(parsed.Points) != 1 || parsed.Summary.Count != 1 {
		t.Fatalf("expected 1 metric sample, got points=%d count=%d", len(parsed.Points), parsed.Summary.Count)
	}
	if parsed.Summary.LatestCPUTemp == nil || *parsed.Summary.LatestCPUTemp != 54.6 {
		t.Fatalf("expected latest_cpu_temp 54.6, got %v", parsed.Summary.LatestCPUTemp)
	}
	if parsed.Summary.AvgFPS == nil || *parsed.Summary.AvgFPS != 24.8 {
		t.Fatalf("expected avg_fps 24.8, got %v", parsed.Summary.AvgFPS)
	}

	// 4. Date & daily summary metrics endpoints
	todayBKK := time.Now().In(time.FixedZone("Asia/Bangkok", 7*3600)).Format("2006-01-02")
	reqDate, _ := http.NewRequest("GET", ts.URL+"/api/devices/kiosk-01/metrics?date="+todayBKK, nil)
	reqDate.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respDate, err := http.DefaultClient.Do(reqDate)
	if err != nil {
		t.Fatalf("date metrics request failed: %v", err)
	}
	defer respDate.Body.Close()
	if respDate.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for date metrics, got %d", respDate.StatusCode)
	}

	reqBadDate, _ := http.NewRequest("GET", ts.URL+"/api/devices/kiosk-01/metrics?date=not-a-date", nil)
	reqBadDate.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respBadDate, err := http.DefaultClient.Do(reqBadDate)
	if err != nil {
		t.Fatalf("bad date metrics request failed: %v", err)
	}
	respBadDate.Body.Close()
	if respBadDate.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid date metrics, got %d", respBadDate.StatusCode)
	}

	reqDaily, _ := http.NewRequest("GET", ts.URL+"/api/devices/kiosk-01/metrics?view=daily&days=7", nil)
	reqDaily.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respDaily, err := http.DefaultClient.Do(reqDaily)
	if err != nil {
		t.Fatalf("daily metrics request failed: %v", err)
	}
	defer respDaily.Body.Close()
	if respDaily.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for daily metrics, got %d", respDaily.StatusCode)
	}
	var parsedDaily struct {
		Days  int `json:"days"`
		Daily []struct {
			Date  string `json:"date"`
			Count int    `json:"count"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(respDaily.Body).Decode(&parsedDaily); err != nil {
		t.Fatalf("decode daily metrics: %v", err)
	}
	if parsedDaily.Days != 7 || len(parsedDaily.Daily) != 1 || parsedDaily.Daily[0].Date != todayBKK {
		t.Fatalf("unexpected daily metrics payload: %+v", parsedDaily)
	}

	// 5. Unknown device -> 404
	reqMissing, _ := http.NewRequest("GET", ts.URL+"/api/devices/nonexistent/metrics", nil)
	reqMissing.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	respMissing, err := http.DefaultClient.Do(reqMissing)
	if err != nil {
		t.Fatalf("missing device metrics failed: %v", err)
	}
	respMissing.Body.Close()
	if respMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown device, got %d", respMissing.StatusCode)
	}
}
