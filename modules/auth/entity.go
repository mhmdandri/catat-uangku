package auth

import (
	"catatan-keuangan/modules/users"
	"time"

	"github.com/google/uuid"
)

type RefreshToken struct {
	ID           uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey"`
	UserID       uuid.UUID  `gorm:"type:uuid;not null;index"`
	FamilyID     *uuid.UUID `gorm:"type:uuid;index"`
	Token        string     `gorm:"type:varchar(255);not null;index"`
	ExpiresAt    time.Time  `gorm:"not null"`
	UsedAt       *time.Time
	RevokedAt    *time.Time
	RotatedFrom  *uuid.UUID `gorm:"type:uuid"`
	ReplacedByID *uuid.UUID `gorm:"type:uuid"`
	CreatedAt    time.Time

	User users.User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}

type PasswordResetToken struct {
	ID        uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey"`
	UserID    uuid.UUID  `gorm:"type:uuid;not null;index"`
	TokenHash string     `gorm:"type:varchar(255);not null;uniqueIndex"`
	ExpiresAt time.Time  `gorm:"not null"`
	UsedAt    *time.Time
	CreatedAt time.Time

	User users.User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}

type EmailVerificationToken struct {
	ID        uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey"`
	UserID    uuid.UUID  `gorm:"type:uuid;not null;index"`
	TokenHash string     `gorm:"type:varchar(255);not null;uniqueIndex"`
	ExpiresAt time.Time  `gorm:"not null"`
	UsedAt    *time.Time
	CreatedAt time.Time

	User users.User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}
