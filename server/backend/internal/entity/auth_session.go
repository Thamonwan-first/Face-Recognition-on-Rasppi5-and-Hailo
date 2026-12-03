package entity

import "time"

type AuthSession struct {
	ID               string
	AdminID          string
	RefreshTokenHash string
	LastActivityAt   time.Time
	ExpiresAt        time.Time
}
