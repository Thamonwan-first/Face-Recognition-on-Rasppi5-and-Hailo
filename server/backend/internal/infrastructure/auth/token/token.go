package token

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidToken = errors.New("invalid or expired token")
)

type Claims struct {
	AdminID     string   `json:"admin_id"`
	SessionID   string   `json:"sid,omitempty"`
	Username    string   `json:"username"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	jwt.RegisteredClaims
}

type TokenMaker struct {
	secretKey []byte
}

func NewTokenMaker(secretKey string) *TokenMaker {
	if secretKey == "" {
		panic("FATAL: JWT secret key must not be empty. Set JWT_SECRET environment variable.")
	}
	return &TokenMaker{secretKey: []byte(secretKey)}
}

func (m *TokenMaker) CreateToken(adminID, username, role string, permissions []string, duration time.Duration) (string, error) {
	return m.CreateSessionToken(adminID, "", username, role, permissions, duration)
}

func (m *TokenMaker) CreateSessionToken(adminID, sessionID, username, role string, permissions []string, duration time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := Claims{
		AdminID:     adminID,
		SessionID:   sessionID,
		Username:    username,
		Role:        role,
		Permissions: permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(duration)),
			Subject:   adminID,
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(m.secretKey)
}

func (m *TokenMaker) VerifyToken(tokenString string) (*Claims, error) {
	parsedToken, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrInvalidToken
		}
		return m.secretKey, nil
	})

	if err != nil {
		return nil, ErrInvalidToken
	}

	claims, ok := parsedToken.Claims.(*Claims)
	if !ok || !parsedToken.Valid {
		return nil, ErrInvalidToken
	}

	return claims, nil
}
