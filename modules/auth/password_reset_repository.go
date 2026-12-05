package auth

import (
	"catatan-keuangan/modules/users"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrInvalidResetToken returned when a password reset token is missing, already used, or expired.
	ErrInvalidResetToken = errors.New("token reset password tidak valid atau sudah kadaluarsa")
)

type PasswordResetRepository interface {
	Create(token PasswordResetToken) (PasswordResetToken, error)
	InvalidateUnusedByUserID(userID uuid.UUID) error
	ConsumeAndUpdatePassword(tokenHash, passwordHash string) error
}

type passwordResetRepository struct {
	db *gorm.DB
}

func NewPasswordResetRepository(db *gorm.DB) *passwordResetRepository {
	return &passwordResetRepository{db: db}
}

func (r *passwordResetRepository) Create(token PasswordResetToken) (PasswordResetToken, error) {
	return token, r.db.Create(&token).Error
}

func (r *passwordResetRepository) InvalidateUnusedByUserID(userID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&PasswordResetToken{}).
		Where("user_id = ? AND used_at IS NULL", userID).
		Update("used_at", now).Error
}

func (r *passwordResetRepository) ConsumeAndUpdatePassword(tokenHash, passwordHash string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var record PasswordResetToken
		err := tx.Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, now).
			First(&record).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidResetToken
			}
			return err
		}

		res := tx.Model(&PasswordResetToken{}).
			Where("id = ? AND used_at IS NULL AND expires_at > ?", record.ID, now).
			Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInvalidResetToken
		}

		userRes := tx.Model(&users.User{}).
			Where("id = ?", record.UserID).
			Update("password", passwordHash)
		if userRes.Error != nil {
			return userRes.Error
		}
		if userRes.RowsAffected == 0 {
			return ErrInvalidResetToken
		}

		if err := tx.Model(&RefreshToken{}).
			Where("user_id = ? AND revoked_at IS NULL", record.UserID).
			Update("revoked_at", now).Error; err != nil {
			return err
		}

		return nil
	})
}
