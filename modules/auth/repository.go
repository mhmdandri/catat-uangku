package auth

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidRefreshToken = errors.New("refresh token tidak valid atau sudah kedaluwarsa")
	ErrRefreshTokenReused  = errors.New("sesi tidak valid karena terdeteksi penggunaan ulang token, silakan masuk kembali")
)

type RotateResult struct {
	UserID       uuid.UUID
	ExpiresAt    time.Time
	FamilyID     uuid.UUID
	UsedGrace    bool
	Reused       bool
	ReplacedByID *uuid.UUID
}

type RefreshRepository interface {
	Create(refreshToken RefreshToken) (RefreshToken, error)
	Revoke(id uuid.UUID) error
	RevokeAllByUserID(userID uuid.UUID) error
	RevokeFamily(familyID uuid.UUID) error
	FindValidByHash(hash string) (RefreshToken, error)
	Rotate(oldHash, newHash string, graceWindow time.Duration) (RotateResult, error)
}

type refreshRepository struct {
	db *gorm.DB
}

func NewRefreshRepository(db *gorm.DB) *refreshRepository {
	return &refreshRepository{db}
}

func (r *refreshRepository) Create(refreshToken RefreshToken) (RefreshToken, error) {
	if refreshToken.ID == uuid.Nil {
		refreshToken.ID = uuid.New()
	}
	if refreshToken.FamilyID == nil {
		fid := refreshToken.ID
		refreshToken.FamilyID = &fid
	}
	return refreshToken, r.db.Create(&refreshToken).Error
}

func (r *refreshRepository) Revoke(id uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&RefreshToken{}).Where("id = ?", id).Update("revoked_at", now).Error
}

func (r *refreshRepository) RevokeAllByUserID(userID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&RefreshToken{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", now).Error
}

func (r *refreshRepository) RevokeFamily(familyID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&RefreshToken{}).
		Where("(family_id = ? OR id = ?) AND revoked_at IS NULL", familyID, familyID).
		Update("revoked_at", now).Error
}

func (r *refreshRepository) FindValidByHash(hash string) (RefreshToken, error) {
	var refreshToken RefreshToken
	err := r.db.Where("token = ? AND revoked_at IS NULL AND used_at IS NULL AND expires_at > ?", hash, time.Now()).First(&refreshToken).Error
	return refreshToken, err
}

func (r *refreshRepository) Rotate(oldHash, newHash string, graceWindow time.Duration) (RotateResult, error) {
	var result RotateResult
	err := r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var old RefreshToken
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("token = ?", oldHash).
			First(&old).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidRefreshToken
			}
			return err
		}

		if !old.ExpiresAt.After(now) {
			return ErrInvalidRefreshToken
		}

		familyID := old.ID
		if old.FamilyID != nil && *old.FamilyID != uuid.Nil {
			familyID = *old.FamilyID
		}

		// Jika token sudah pernah dipakai untuk rotasi:
		// - dalam graceWindow dan token pengganti masih aktif -> izinkan concurrent refresh
		// - di luar graceWindow atau token pengganti sudah dicabut -> reuse terdeteksi, cabut seluruh family
		if old.UsedAt != nil {
			if graceWindow > 0 && now.Sub(*old.UsedAt) <= graceWindow && old.ReplacedByID != nil {
				var replacement RefreshToken
				repErr := tx.Where("id = ? AND revoked_at IS NULL AND expires_at > ?", *old.ReplacedByID, now).
					First(&replacement).Error
				if repErr == nil {
					result = RotateResult{
						UserID:       old.UserID,
						ExpiresAt:    old.ExpiresAt,
						FamilyID:     familyID,
						UsedGrace:    true,
						ReplacedByID: old.ReplacedByID,
					}
					return nil
				}
			}
			if err := tx.Model(&RefreshToken{}).
				Where("(family_id = ? OR id = ?) AND revoked_at IS NULL", familyID, familyID).
				Update("revoked_at", now).Error; err != nil {
				return err
			}
			result = RotateResult{FamilyID: familyID, Reused: true}
			return ErrRefreshTokenReused
		}

		// Token sudah dicabut (mis. logout / ganti password / reuse sebelumnya)
		if old.RevokedAt != nil {
			if err := tx.Model(&RefreshToken{}).
				Where("(family_id = ? OR id = ?) AND revoked_at IS NULL", familyID, familyID).
				Update("revoked_at", now).Error; err != nil {
				return err
			}
			result = RotateResult{FamilyID: familyID, Reused: true}
			return ErrRefreshTokenReused
		}

		newID := uuid.New()
		oldID := old.ID
		next := RefreshToken{
			ID:          newID,
			UserID:      old.UserID,
			FamilyID:    &familyID,
			Token:       newHash,
			ExpiresAt:   old.ExpiresAt,
			RotatedFrom: &oldID,
			CreatedAt:   now,
		}
		if err := tx.Create(&next).Error; err != nil {
			return err
		}

		upd := tx.Model(&RefreshToken{}).
			Where("id = ? AND used_at IS NULL AND revoked_at IS NULL", old.ID).
			Updates(map[string]interface{}{
				"used_at":        now,
				"revoked_at":     now,
				"replaced_by_id": newID,
				"family_id":      familyID,
			})
		if upd.Error != nil {
			return upd.Error
		}
		if upd.RowsAffected == 0 {
			return ErrInvalidRefreshToken
		}

		result = RotateResult{
			UserID:    old.UserID,
			ExpiresAt: old.ExpiresAt,
			FamilyID:  familyID,
		}
		return nil
	})
	return result, err
}
