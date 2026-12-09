package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"attendance-backend/internal/entity"
	"attendance-backend/internal/infrastructure/auth/hasher"
	"attendance-backend/internal/infrastructure/auth/token"
	"attendance-backend/internal/repository"
	"github.com/google/uuid"
)

type AuthUseCase struct {
	adminRepo   repository.AdminRepository
	auditRepo   repository.AuditRepository
	sessionRepo repository.AuthSessionRepository
	tokenMaker  *token.TokenMaker
}

const (
	AccessTokenTTL     = 15 * time.Minute
	SessionIdleTTL     = 16 * time.Minute
	SessionMaxLifetime = 7 * 24 * time.Hour
)

func NewAuthUseCase(adminRepo repository.AdminRepository, auditRepo repository.AuditRepository, tokenMaker *token.TokenMaker, sessionRepo repository.AuthSessionRepository) *AuthUseCase {
	return &AuthUseCase{
		adminRepo:   adminRepo,
		auditRepo:   auditRepo,
		sessionRepo: sessionRepo,
		tokenMaker:  tokenMaker,
	}
}

type LoginResponse struct {
	AccessToken      string        `json:"access_token"`
	TokenType        string        `json:"token_type"`
	User             *entity.Admin `json:"user"`
	Admin            *entity.Admin `json:"admin"`
	RefreshToken     string        `json:"-"`
	RefreshExpiresAt time.Time     `json:"-"`
}

func (uc *AuthUseCase) Login(ctx context.Context, username, password string) (*LoginResponse, error) {
	if uc.sessionRepo == nil {
		return nil, errors.New("auth session repository is not configured")
	}
	admin, err := uc.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return nil, entity.ErrUnauthorized
	}

	if !hasher.CheckPassword(password, admin.PasswordHash) {
		return nil, entity.ErrUnauthorized
	}

	now := time.Now().UTC()
	_ = uc.adminRepo.UpdateLastLogin(ctx, admin.ID, now)
	admin.LastLogin = &now

	sessionID := uuid.NewString()
	refreshToken, err := newRefreshToken()
	if err != nil {
		return nil, entity.ErrInternalServer
	}
	expiresAt := now.Add(SessionMaxLifetime)
	session := &entity.AuthSession{
		ID:               sessionID,
		AdminID:          admin.ID,
		RefreshTokenHash: hashRefreshToken(refreshToken),
		LastActivityAt:   now,
		ExpiresAt:        expiresAt,
	}
	if err := uc.sessionRepo.Create(ctx, session); err != nil {
		return nil, entity.ErrInternalServer
	}

	accessToken, err := uc.tokenMaker.CreateSessionToken(admin.ID, sessionID, admin.Username, admin.Role, admin.Permissions, AccessTokenTTL)
	if err != nil {
		_ = uc.sessionRepo.Revoke(ctx, sessionID, now)
		return nil, entity.ErrInternalServer
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &admin.ID,
		Action:     "admin.login",
		TargetType: "admin",
		TargetID:   admin.ID,
		CreatedAt:  now,
	})

	return &LoginResponse{
		AccessToken:      accessToken,
		TokenType:        "bearer",
		User:             admin,
		Admin:            admin,
		RefreshToken:     refreshToken,
		RefreshExpiresAt: expiresAt,
	}, nil
}

func (uc *AuthUseCase) Refresh(ctx context.Context, refreshToken string) (*LoginResponse, error) {
	if uc.sessionRepo == nil || refreshToken == "" {
		return nil, entity.ErrUnauthorized
	}
	now := time.Now().UTC()
	currentHash := hashRefreshToken(refreshToken)
	session, err := uc.sessionRepo.FindActiveByRefreshTokenHash(ctx, currentHash, now, SessionIdleTTL)
	if err != nil {
		return nil, err
	}
	admin, err := uc.adminRepo.GetByID(ctx, session.AdminID)
	if err != nil {
		return nil, entity.ErrUnauthorized
	}
	nextRefreshToken, err := newRefreshToken()
	if err != nil {
		return nil, entity.ErrInternalServer
	}
	accessToken, err := uc.tokenMaker.CreateSessionToken(admin.ID, session.ID, admin.Username, admin.Role, admin.Permissions, AccessTokenTTL)
	if err != nil {
		return nil, entity.ErrInternalServer
	}
	rotatedSession, err := uc.sessionRepo.RotateRefreshToken(ctx, currentHash, hashRefreshToken(nextRefreshToken), now, SessionIdleTTL)
	if err != nil {
		return nil, err
	}
	return &LoginResponse{
		AccessToken:      accessToken,
		TokenType:        "bearer",
		User:             admin,
		Admin:            admin,
		RefreshToken:     nextRefreshToken,
		RefreshExpiresAt: rotatedSession.ExpiresAt,
	}, nil
}

func (uc *AuthUseCase) TouchSession(ctx context.Context, sessionID string) (bool, error) {
	if uc.sessionRepo == nil {
		return false, errors.New("auth session repository is not configured")
	}
	return uc.sessionRepo.Touch(ctx, sessionID, time.Now().UTC(), SessionIdleTTL)
}

func (uc *AuthUseCase) Logout(ctx context.Context, sessionID, refreshToken string) error {
	if uc.sessionRepo == nil {
		return errors.New("auth session repository is not configured")
	}
	now := time.Now().UTC()
	if sessionID != "" {
		if err := uc.sessionRepo.Revoke(ctx, sessionID, now); err != nil {
			return err
		}
	}
	if refreshToken != "" {
		return uc.sessionRepo.RevokeByRefreshTokenHash(ctx, hashRefreshToken(refreshToken), now)
	}
	return nil
}

func (uc *AuthUseCase) SessionIDFromAccessToken(accessToken string) string {
	claims, err := uc.tokenMaker.VerifyToken(accessToken)
	if err != nil {
		return ""
	}
	return claims.SessionID
}

func (uc *AuthUseCase) SessionRepository() repository.AuthSessionRepository {
	return uc.sessionRepo
}

// ValidateRefreshSession checks whether a refresh token belongs to an active, non-expired session without rotating it.
func (uc *AuthUseCase) ValidateRefreshSession(ctx context.Context, refreshToken string) (bool, error) {
	if uc.sessionRepo == nil || refreshToken == "" {
		return false, nil
	}
	_, err := uc.sessionRepo.FindActiveByRefreshTokenHash(ctx, hashRefreshToken(refreshToken), time.Now().UTC(), SessionIdleTTL)
	if err != nil {
		if errors.Is(err, entity.ErrNotFound) || errors.Is(err, entity.ErrUnauthorized) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func newRefreshToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func hashRefreshToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (uc *AuthUseCase) GetCurrentAdmin(ctx context.Context, adminID string) (*entity.Admin, error) {
	return uc.adminRepo.GetByID(ctx, adminID)
}

type CreateAdminDTO struct {
	Username    string   `json:"username" binding:"required"`
	Password    string   `json:"password" binding:"required"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

type UpdateAdminDTO struct {
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

type ChangePasswordDTO struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

func (uc *AuthUseCase) ListAdmins(ctx context.Context) ([]*entity.Admin, error) {
	return uc.adminRepo.List(ctx)
}

func (uc *AuthUseCase) CreateAdmin(ctx context.Context, performerID string, dto *CreateAdminDTO) (*entity.Admin, error) {
	if dto.Username == "" || dto.Password == "" {
		return nil, errors.New("username and password are required")
	}

	// Check existing username
	existing, _ := uc.adminRepo.GetByUsername(ctx, dto.Username)
	if existing != nil {
		return nil, errors.New("ชื่อผู้ใช้งานนี้มีอยู่ในระบบแล้ว")
	}

	if len(dto.Password) < 6 {
		return nil, errors.New("รหัสผ่านต้องมีความยาวอย่างน้อย 6 ตัวอักษร")
	}

	hash, err := hasher.HashPassword(dto.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	role := dto.Role
	if role == "" {
		role = "viewer"
	}
	perms := dto.Permissions
	if perms == nil {
		perms = []string{}
	}

	now := time.Now().UTC()
	newAdmin := &entity.Admin{
		ID:           uuid.NewString(),
		Username:     dto.Username,
		PasswordHash: hash,
		Role:         role,
		Permissions:  perms,
		CreatedAt:    now,
	}

	if err := uc.adminRepo.Create(ctx, newAdmin); err != nil {
		return nil, err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &performerID,
		Action:     "admin.create",
		TargetType: "admin",
		TargetID:   newAdmin.ID,
		Detail:     fmt.Sprintf("สร้างผู้ดูแลระบบ: %s (บทบาท: %s)", newAdmin.Username, newAdmin.Role),
		CreatedAt:  now,
	})

	return newAdmin, nil
}

func (uc *AuthUseCase) UpdateAdmin(ctx context.Context, performerID, id string, dto *UpdateAdminDTO) (*entity.Admin, error) {
	admin, err := uc.adminRepo.GetByID(ctx, id)
	if err != nil {
		return nil, errors.New("ไม่พบบัญชีผู้ใช้นี้ในระบบ")
	}

	if dto.Role != "" {
		admin.Role = dto.Role
	}
	if dto.Permissions != nil {
		admin.Permissions = dto.Permissions
	}

	if err := uc.adminRepo.Update(ctx, admin); err != nil {
		return nil, err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &performerID,
		Action:     "admin.update",
		TargetType: "admin",
		TargetID:   admin.ID,
		Detail:     fmt.Sprintf("แก้ไขสิทธิ์ผู้ดูแลระบบ: %s", admin.Username),
		CreatedAt:  time.Now().UTC(),
	})

	return admin, nil
}

func (uc *AuthUseCase) DeleteAdmin(ctx context.Context, performerID, id string) error {
	if performerID == id {
		return errors.New("ไม่สามารถลบบัญชีของตนเองที่กำลังเข้าใช้งานอยู่ได้")
	}

	admin, err := uc.adminRepo.GetByID(ctx, id)
	if err != nil {
		return errors.New("ไม่พบบัญชีผู้ใช้นี้ในระบบ")
	}

	if admin.Username == "admin" {
		return errors.New("ไม่อนุญาตให้ลบบัญชีผู้ดูแลระบบหลัก (admin)")
	}

	if err := uc.adminRepo.Delete(ctx, id); err != nil {
		return err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &performerID,
		Action:     "admin.delete",
		TargetType: "admin",
		TargetID:   id,
		Detail:     fmt.Sprintf("ลบบัญชีผู้ดูแลระบบ: %s", admin.Username),
		CreatedAt:  time.Now().UTC(),
	})

	return nil
}

func (uc *AuthUseCase) ChangePassword(ctx context.Context, adminID, oldPassword, newPassword string) error {
	admin, err := uc.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return errors.New("ไม่พบบัญชีผู้ใช้งาน")
	}

	if !hasher.CheckPassword(oldPassword, admin.PasswordHash) {
		return errors.New("รหัสผ่านเดิมไม่ถูกต้อง")
	}

	if len(newPassword) < 6 {
		return errors.New("รหัสผ่านใหม่ต้องมีความยาวอย่างน้อย 6 ตัวอักษร")
	}

	newHash, err := hasher.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash new password: %w", err)
	}

	if err := uc.adminRepo.UpdatePassword(ctx, adminID, newHash); err != nil {
		return err
	}

	_ = uc.auditRepo.Log(ctx, &entity.AuditLog{
		AdminID:    &adminID,
		Action:     "admin.change_password",
		TargetType: "admin",
		TargetID:   adminID,
		Detail:     "เปลี่ยนรหัสผ่านสำเร็จ",
		CreatedAt:  time.Now().UTC(),
	})

	return nil
}
