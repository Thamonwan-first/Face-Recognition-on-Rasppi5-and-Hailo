package http

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/infrastructure/util/broker"
	"attendance-backend/internal/usecase"
	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authUC *usecase.AuthUseCase
}

func NewAuthHandler(authUC *usecase.AuthUseCase) *AuthHandler {
	return &AuthHandler{authUC: authUC}
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := h.authUC.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, entity.ErrUnauthorized) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid username or password"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to create login session"})
		return
	}

	setRefreshCookie(c, resp.RefreshToken, resp.RefreshExpiresAt)
	c.JSON(http.StatusOK, resp)
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	if !sameOriginRequest(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cross-origin authentication request rejected"})
		return
	}
	cookie, err := c.Cookie(refreshCookieName)
	if err != nil {
		clearRefreshCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Refresh token is required"})
		return
	}

	resp, err := h.authUC.Refresh(c.Request.Context(), cookie)
	if err != nil {
		clearRefreshCookie(c)
		if errors.Is(err, entity.ErrUnauthorized) || errors.Is(err, entity.ErrNotFound) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Session expired"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to refresh session"})
		return
	}

	setRefreshCookie(c, resp.RefreshToken, resp.RefreshExpiresAt)
	c.JSON(http.StatusOK, gin.H{
		"access_token": resp.AccessToken,
		"token_type":   resp.TokenType,
		"user":         resp.User,
	})
}

func (h *AuthHandler) Activity(c *gin.Context) {
	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	active, err := h.authUC.TouchSession(c.Request.Context(), claims.SessionID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to update session activity"})
		return
	}
	if !active {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Session expired"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AuthHandler) Logout(c *gin.Context) {
	if !sameOriginRequest(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cross-origin authentication request rejected"})
		return
	}
	refreshToken, _ := c.Cookie(refreshCookieName)
	sessionID := ""
	if claimsVal, exists := c.Get(ContextAdminKey); exists {
		sessionID = claimsVal.(*token.Claims).SessionID
	}
	if sessionID == "" {
		fields := strings.Fields(c.GetHeader("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			sessionID = h.authUC.SessionIDFromAccessToken(fields[1])
		}
	}
	if err := h.authUC.Logout(c.Request.Context(), sessionID, refreshToken); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Unable to revoke session"})
		return
	}
	clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

const refreshCookieName = "refresh_token"

func setRefreshCookie(c *gin.Context, value string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(refreshCookieName, value, maxAge, "/", "", requestIsHTTPS(c), true)
	c.Header("Cache-Control", "no-store")
}

func clearRefreshCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(refreshCookieName, "", -1, "/", "", requestIsHTTPS(c), true)
	c.Header("Cache-Control", "no-store")
}

func requestIsHTTPS(c *gin.Context) bool {
	return c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
}

func sameOriginRequest(c *gin.Context) bool {
	origin := c.GetHeader("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, c.Request.Host) {
		return false
	}
	if requestIsHTTPS(c) {
		return parsed.Scheme == "https"
	}
	return parsed.Scheme == "http"
}

func (h *AuthHandler) Me(c *gin.Context) {
	claimsVal, exists := c.Get(ContextAdminKey)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	claims := claimsVal.(*token.Claims)

	admin, err := h.authUC.GetCurrentAdmin(c.Request.Context(), claims.AdminID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Admin not found"})
		return
	}

	c.JSON(http.StatusOK, admin)
}

func (h *AuthHandler) ListAdmins(c *gin.Context) {
	admins, err := h.authUC.ListAdmins(c.Request.Context())
	if err != nil {
		respondInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, admins)
}

func (h *AuthHandler) CreateAdmin(c *gin.Context) {
	var dto usecase.CreateAdminDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	newAdmin, err := h.authUC.CreateAdmin(c.Request.Context(), claims.AdminID, &dto)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, newAdmin)
}

func (h *AuthHandler) UpdateAdmin(c *gin.Context) {
	id := c.Param("id")
	var dto usecase.UpdateAdminDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	admin, err := h.authUC.UpdateAdmin(c.Request.Context(), claims.AdminID, id, &dto)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, admin)
}

func (h *AuthHandler) DeleteAdmin(c *gin.Context) {
	id := c.Param("id")
	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	if err := h.authUC.DeleteAdmin(c.Request.Context(), claims.AdminID, id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var dto usecase.ChangePasswordDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	if err := h.authUC.ChangePassword(c.Request.Context(), claims.AdminID, dto.OldPassword, dto.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "เปลี่ยนรหัสผ่านสำเร็จ"})
}

// ---------------- Device Handler ----------------

type DeviceHandler struct {
	deviceUC *usecase.DeviceUseCase
	broker   *broker.EventBroker
}

func NewDeviceHandler(deviceUC *usecase.DeviceUseCase, b ...*broker.EventBroker) *DeviceHandler {
	var brokerInst *broker.EventBroker
	if len(b) > 0 {
		brokerInst = b[0]
	}
	return &DeviceHandler{deviceUC: deviceUC, broker: brokerInst}
}

func (h *DeviceHandler) List(c *gin.Context) {
	devices, err := h.deviceUC.List(c.Request.Context())
	if err != nil {
		respondInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, devices)
}

func (h *DeviceHandler) Register(c *gin.Context) {
	var dto usecase.DeviceDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	resp, err := h.deviceUC.Register(c.Request.Context(), claims.AdminID, &dto)
	if err != nil {
		respondInternalError(c, err)
		return
	}

	if h.broker != nil && resp.Device != nil {
		h.broker.Publish(broker.Event{
			Type:    "device",
			Payload: gin.H{"action": "registered", "device_id": resp.Device.ID},
		})
	}

	c.JSON(http.StatusCreated, resp)
}

func (h *DeviceHandler) Update(c *gin.Context) {
	id := c.Param("id")
	var dto usecase.UpdateDeviceDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ข้อมูลไม่ถูกต้อง: " + err.Error()})
		return
	}
	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	dev, err := h.deviceUC.Update(c.Request.Context(), claims.AdminID, id, &dto)
	if err != nil {
		respondInternalError(c, err)
		return
	}
	if h.broker != nil && dev != nil {
		h.broker.Publish(broker.Event{
			Type:    "device",
			Payload: gin.H{"action": "updated", "device_id": dev.ID, "mode": dev.Mode, "name": dev.Name},
		})
	}
	c.JSON(http.StatusOK, dev)
}

func (h *DeviceHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	if err := h.deviceUC.Delete(c.Request.Context(), claims.AdminID, id); err != nil {
		respondInternalError(c, err)
		return
	}

	if h.broker != nil {
		h.broker.Publish(broker.Event{
			Type:    "device",
			Payload: gin.H{"action": "deleted", "device_id": id},
		})
	}

	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *DeviceHandler) UpdateMode(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Mode string `json:"mode"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ข้อมูลไม่ถูกต้อง"})
		return
	}
	claims := c.MustGet(ContextAdminKey).(*token.Claims)
	if err := h.deviceUC.UpdateMode(c.Request.Context(), claims.AdminID, id, req.Mode); err != nil {
		respondInternalError(c, err)
		return
	}
	if h.broker != nil {
		h.broker.Publish(broker.Event{
			Type:    "device",
			Payload: gin.H{"action": "mode_updated", "device_id": id, "mode": req.Mode},
		})
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "mode": req.Mode})
}

func (h *DeviceHandler) Metrics(c *gin.Context) {
	id := c.Param("id")
	ctx := c.Request.Context()

	var (
		resp *usecase.DeviceMetricsResponse
		err  error
	)

	if dateStr := strings.TrimSpace(c.Query("date")); dateStr != "" {
		resp, err = h.deviceUC.GetMetricsForDate(ctx, id, dateStr)
	} else if c.Query("view") == "daily" || strings.TrimSpace(c.Query("days")) != "" {
		days := 7
		if rawDays := strings.TrimSpace(c.Query("days")); rawDays != "" {
			if parsed, parseErr := strconv.Atoi(rawDays); parseErr == nil {
				days = parsed
			}
		}
		resp, err = h.deviceUC.GetDailyMetrics(ctx, id, days)
	} else {
		hours := 24
		if raw := strings.TrimSpace(c.Query("hours")); raw != "" {
			if parsed, parseErr := strconv.Atoi(raw); parseErr == nil {
				hours = parsed
			}
		}
		live := c.Query("live") == "1" || c.Query("live") == "true"
		resp, err = h.deviceUC.GetMetrics(ctx, id, hours, live)
	}

	if err != nil {
		if errors.Is(err, entity.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Device not found"})
			return
		}
		if errors.Is(err, entity.ErrInvalidInput) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		respondInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}
