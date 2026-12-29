package database

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/auth"
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"catatan-keuangan/modules/groups"
	"catatan-keuangan/modules/invitations"
	"catatan-keuangan/modules/notifications"
	splitbills "catatan-keuangan/modules/split_bills"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"catatan-keuangan/modules/transactions"
	userprofile "catatan-keuangan/modules/user_profile"
	"catatan-keuangan/modules/users"
	"fmt"
	"log"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func ConnectDB() {
	c := config.Cfg
	dsn := fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=%s TimeZone=Asia/Jakarta",
		c.DBHost,
		c.DBUser,
		c.DBPassword,
		c.DBName,
		c.DBPort,
		c.DBSSLMode,
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		NowFunc: func() time.Time {
			return time.Now().In(common.JakartaLocation())
		},
	})
	if err != nil {
		log.Fatal("Gagal membuat koneksi ke database", err)
	}
	DB = db
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`).Error; err != nil {
		log.Fatal("Gagal mengaktifkan ekstensi uuid-ossp", err)
	}
	err = db.AutoMigrate(
		&users.User{},
		&users.EmailChangeToken{},
		&groups.Group{},
		&categories.Category{},
		&accounts.Account{},
		&groupmembers.GroupMember{},
		&invitations.Invitation{},
		&transactions.Transactions{},
		&transactionlines.TransactionLine{},
		&attachments.Attachment{},
		&auth.RefreshToken{},
		&auth.PasswordResetToken{},
		&auth.EmailVerificationToken{},
		&userprofile.UserProfile{},
		&notifications.Notification{},
		&splitbills.SplitBill{},
		&splitbills.SplitBillShare{},
		&splitbills.SplitBillItem{},
	)
	if err != nil {
		log.Fatal("Gagal melakukan migrasi database", err)
	}
	if err := ensureInvitationUniqueIndex(db); err != nil {
		log.Fatal("Gagal membuat unique index undangan", err)
	}
	if err := ensureNotificationSchema(db); err != nil {
		log.Fatal("Gagal membuat schema notifikasi", err)
	}
	if err := ensurePeriodStartDayDefaults(db); err != nil {
		log.Fatal("Gagal memastikan default tanggal mulai periode", err)
	}
	if err := ensureRefreshTokenSchema(db); err != nil {
		log.Fatal("Gagal memastikan schema refresh token", err)
	}
	seedCategories(db)
}

func ensureRefreshTokenSchema(db *gorm.DB) error {
	if err := db.Exec(`
		UPDATE refresh_tokens
		SET family_id = id
		WHERE family_id IS NULL;
	`).Error; err != nil {
		return err
	}
	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user_active
		ON refresh_tokens (user_id, revoked_at)
		WHERE revoked_at IS NULL;
	`).Error; err != nil {
		return err
	}
	return nil
}

func ensurePeriodStartDayDefaults(db *gorm.DB) error {
	if err := db.Exec(`
		UPDATE user_profiles
		SET period_start_day = 1
		WHERE period_start_day IS NULL OR period_start_day < 1 OR period_start_day > 31;
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		UPDATE groups
		SET period_start_day = 1
		WHERE period_start_day IS NULL OR period_start_day < 1 OR period_start_day > 31;
	`).Error
}

func ensureInvitationUniqueIndex(db *gorm.DB) error {
	if err := db.Exec(`
		UPDATE invitations
		SET status = 'expired'
		WHERE status = 'pending' AND expired_at <= NOW();
	`).Error; err != nil {
		return err
	}
	if err := db.Exec(`
		WITH ranked AS (
			SELECT id, ROW_NUMBER() OVER (PARTITION BY group_id, LOWER(invitee_email) ORDER BY created_at DESC, id DESC) AS rn
			FROM invitations
			WHERE status = 'pending'
		)
		UPDATE invitations
		SET status = 'revoked'
		WHERE id IN (SELECT id FROM ranked WHERE rn > 1);
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS uq_pending_invitation_group_email
		ON invitations (group_id, LOWER(invitee_email))
		WHERE status = 'pending';
	`).Error
}

func ensureNotificationSchema(db *gorm.DB) error {
	if err := db.Exec(`
		DO $$
		BEGIN
			IF NOT EXISTS (
				SELECT 1 FROM pg_constraint WHERE conname = 'fk_notifications_user_id'
			) THEN
				ALTER TABLE notifications
				ADD CONSTRAINT fk_notifications_user_id
				FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
			END IF;
		END $$;
	`).Error; err != nil {
		return err
	}
	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_notifications_user_created
		ON notifications (user_id, created_at DESC, id DESC);
	`).Error; err != nil {
		return err
	}
	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_notifications_user_unread
		ON notifications (user_id, created_at DESC)
		WHERE read_at IS NULL;
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_notifications_user_entity
		ON notifications (user_id, entity_type, entity_id)
		WHERE entity_id IS NOT NULL;
	`).Error
}
