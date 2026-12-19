package auth

import (
	"catatan-keuangan/modules/users"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	// ErrInvalidVerificationToken returned when an email verification token is missing, already used, or expired.
	ErrInvalidVerificationToken = errors.New("token verifikasi email tidak valid atau sudah kadaluarsa")
	// ErrEmailNotVerified returned when a user tries to log in before verifying their email address.
	ErrEmailNotVerified = errors.New("email belum diverifikasi, silakan cek kotak masuk email Anda")
	// ErrVerificationCooldown returned when resend verification is requested too frequently.
	ErrVerificationCooldown = errors.New("tunggu 60 detik sebelum mengirim ulang email verifikasi")
)

type EmailVerificationRepository interface {
	Create(token EmailVerificationToken) (EmailVerificationToken, error)
	InvalidateUnusedByUserID(userID uuid.UUID) error
	LatestByUserID(userID uuid.UUID) (EmailVerificationToken, error)
	ConsumeAndVerifyEmail(tokenHash string) error
	DeleteByID(id uuid.UUID) error
}

func (r *emailVerificationRepository) DeleteByID(id uuid.UUID) error {
	return r.db.Where("id = ?", id).Delete(&EmailVerificationToken{}).Error
}

type emailVerificationRepository struct {
	db *gorm.DB
}

func NewEmailVerificationRepository(db *gorm.DB) *emailVerificationRepository {
	return &emailVerificationRepository{db: db}
}

func (r *emailVerificationRepository) Create(token EmailVerificationToken) (EmailVerificationToken, error) {
	return token, r.db.Create(&token).Error
}

func (r *emailVerificationRepository) InvalidateUnusedByUserID(userID uuid.UUID) error {
	now := time.Now()
	return r.db.Model(&EmailVerificationToken{}).
		Where("user_id = ? AND used_at IS NULL", userID).
		Update("used_at", now).Error
}

func (r *emailVerificationRepository) LatestByUserID(userID uuid.UUID) (EmailVerificationToken, error) {
	var record EmailVerificationToken
	err := r.db.Where("user_id = ?", userID).
		Order("created_at DESC").
		First(&record).Error
	return record, err
}

func (r *emailVerificationRepository) ConsumeAndVerifyEmail(tokenHash string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var record EmailVerificationToken
		err := tx.Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokenHash, now).
			First(&record).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalidVerificationToken
			}
			return err
		}

		res := tx.Model(&EmailVerificationToken{}).
			Where("id = ? AND used_at IS NULL AND expires_at > ?", record.ID, now).
			Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInvalidVerificationToken
		}

		userRes := tx.Model(&users.User{}).
			Where("id = ?", record.UserID).
			Update("email_verified_at", now)
		if userRes.Error != nil {
			return userRes.Error
		}
		if userRes.RowsAffected == 0 {
			return ErrInvalidVerificationToken
		}

		// Invalidate any other outstanding verification tokens for this user.
		if err := tx.Model(&EmailVerificationToken{}).
			Where("user_id = ? AND used_at IS NULL", record.UserID).
			Update("used_at", now).Error; err != nil {
			return err
		}

		return nil
	})
}
