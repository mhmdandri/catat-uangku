package users

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrInvalidEmailChangeToken = errors.New("token verifikasi perubahan email tidak valid atau sudah kadaluarsa")
	ErrEmailAlreadyInUse       = errors.New("alamat email sudah digunakan oleh akun lain")
)

type EmailChangeRepository interface {
	Create(token EmailChangeToken) (EmailChangeToken, error)
	InvalidateUnusedByUserID(userID uuid.UUID) error
	ConsumeAndApplyEmailChange(tokenHash string) (uuid.UUID, error)
}

type emailChangeRepository struct {
	db *gorm.DB
}

func NewEmailChangeRepository(db *gorm.DB) *emailChangeRepository {
	return &emailChangeRepository{db: db}
}

func (r *emailChangeRepository) Create(token EmailChangeToken) (EmailChangeToken, error) {
	return token, r.db.Create(&token).Error
}

func (r *emailChangeRepository) InvalidateUnusedByUserID(userID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&EmailChangeToken{}).
		Where("user_id = ? AND used_at IS NULL", userID).
		Update("used_at", now).Error
}

func (r *emailChangeRepository) ConsumeAndApplyEmailChange(tokenHash string) (uuid.UUID, error) {
	var affectedUserID uuid.UUID
	err := r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var record EmailChangeToken
		if err := tx.Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, now).
			First(&record).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidEmailChangeToken
			}
			return err
		}

		res := tx.Model(&EmailChangeToken{}).
			Where("id = ? AND used_at IS NULL AND expires_at > ?", record.ID, now).
			Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInvalidEmailChangeToken
		}

		normalizedEmail := strings.TrimSpace(strings.ToLower(record.NewEmail))
		var conflictCount int64
		if err := tx.Model(&User{}).
			Where("LOWER(email) = LOWER(?) AND id <> ?", normalizedEmail, record.UserID).
			Count(&conflictCount).Error; err != nil {
			return err
		}
		if conflictCount > 0 {
			return ErrEmailAlreadyInUse
		}

		userRes := tx.Model(&User{}).
			Where("id = ?", record.UserID).
			Updates(map[string]interface{}{
				"email":             normalizedEmail,
				"email_verified_at": now,
			})
		if userRes.Error != nil {
			return userRes.Error
		}
		if userRes.RowsAffected == 0 {
			return ErrInvalidEmailChangeToken
		}

		// Sinkronkan email di user_profiles bila tersedia.
		if err := tx.Table("user_profiles").
			Where("user_id = ?", record.UserID).
			Update("email", normalizedEmail).Error; err != nil {
			return err
		}

		// Batalkan token perubahan email lainnya yang belum dipakai.
		if err := tx.Model(&EmailChangeToken{}).
			Where("user_id = ? AND used_at IS NULL", record.UserID).
			Update("used_at", now).Error; err != nil {
			return err
		}

		// Cabut seluruh sesi refresh token milik user setelah perubahan email utama.
		if err := tx.Table("refresh_tokens").
			Where("user_id = ? AND revoked_at IS NULL", record.UserID).
			Update("revoked_at", now).Error; err != nil {
			return err
		}

		affectedUserID = record.UserID
		return nil
	})
	return affectedUserID, err
}
