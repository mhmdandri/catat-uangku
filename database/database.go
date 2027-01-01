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
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	defaultDBConnectMaxRetries = 10
	defaultDBConnectRetryDelay = 2 * time.Second
	defaultDBPingTimeout       = 5 * time.Second
)

var DB *gorm.DB

// InitOptions memungkinkan injeksi dialector/sleep/timeout untuk pengujian terisolasi.
type InitOptions struct {
	OpenDialector func(dsn string) gorm.Dialector
	Sleep         func(time.Duration)
	PingTimeout   time.Duration
	NowFunc       func() time.Time
}

// BuildDSN memvalidasi field koneksi database dan membentuk DSN PostgreSQL.
func BuildDSN(c *config.Config) (string, error) {
	if c == nil {
		return "", errors.New("konfigurasi database tidak tersedia")
	}
	host := strings.TrimSpace(c.DBHost)
	port := strings.TrimSpace(c.DBPort)
	user := strings.TrimSpace(c.DBUser)
	name := strings.TrimSpace(c.DBName)
	sslMode := strings.TrimSpace(c.DBSSLMode)
	if sslMode == "" {
		sslMode = "disable"
	}

	var missing []string
	if host == "" {
		missing = append(missing, "DB_HOST")
	}
	if port == "" {
		missing = append(missing, "DB_PORT")
	}
	if user == "" {
		missing = append(missing, "DB_USER")
	}
	if name == "" {
		missing = append(missing, "DB_NAME")
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("konfigurasi database belum lengkap: %s wajib diisi", strings.Join(missing, ", "))
	}

	return fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=%s TimeZone=Asia/Jakarta",
		host,
		user,
		c.DBPassword,
		name,
		port,
		sslMode,
	), nil
}

// ConnectDB membuka koneksi database global sesuai config.Cfg.
func ConnectDB() {
	db, err := InitDB(config.Cfg)
	if err != nil {
		log.Fatal("Gagal inisialisasi database: ", err)
	}
	DB = db
}

// InitDB membuka koneksi PostgreSQL dengan retry readiness check dan menjalankan auto-migration
// hanya apabila c.DBAutoMigrate bernilai true.
func InitDB(c *config.Config) (*gorm.DB, error) {
	return InitDBWithOptions(c, InitOptions{})
}

// InitDBWithOptions sama dengan InitDB dengan opsi dependensi yang dapat di-override untuk pengujian.
func InitDBWithOptions(c *config.Config, opts InitOptions) (*gorm.DB, error) {
	dsn, err := BuildDSN(c)
	if err != nil {
		return nil, err
	}

	openDialector := opts.OpenDialector
	ownsPool := false
	if openDialector == nil {
		openDialector = postgres.Open
		ownsPool = true
	}
	sleepFn := opts.Sleep
	if sleepFn == nil {
		sleepFn = time.Sleep
	}
	pingTimeout := opts.PingTimeout
	if pingTimeout <= 0 {
		pingTimeout = defaultDBPingTimeout
	}
	nowFunc := opts.NowFunc
	if nowFunc == nil {
		nowFunc = func() time.Time {
			return time.Now().In(common.JakartaLocation())
		}
	}

	maxRetries := c.DBConnectMaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultDBConnectMaxRetries
	}
	retryDelay := c.DBConnectRetryDelay
	if retryDelay <= 0 {
		retryDelay = defaultDBConnectRetryDelay
	}

	var db *gorm.DB
	var lastErr error
	for attempt := 1; attempt <= maxRetries; attempt++ {
		candidate, openErr := gorm.Open(openDialector(dsn), &gorm.Config{
			NowFunc: nowFunc,
		})
		if openErr == nil {
			sqlDB, sqlErr := candidate.DB()
			if sqlErr != nil {
				openErr = sqlErr
			} else {
				pingCtx, cancel := context.WithTimeout(context.Background(), pingTimeout)
				pingErr := sqlDB.PingContext(pingCtx)
				cancel()
				if pingErr == nil {
					db = candidate
					lastErr = nil
					break
				}
				openErr = pingErr
				if ownsPool {
					_ = sqlDB.Close()
				}
			}
		}

		lastErr = openErr
		log.Printf("[database] percobaan koneksi %d/%d gagal: %v", attempt, maxRetries, openErr)
		if attempt < maxRetries {
			sleepFn(retryDelay)
		}
	}
	if lastErr != nil || db == nil {
		return nil, fmt.Errorf("gagal terhubung ke database setelah %d percobaan: %w", maxRetries, lastErr)
	}

	if c.DBAutoMigrate {
		log.Println("[database] DB_AUTO_MIGRATE=true: menjalankan auto-migration schema dan seeding kategori")
		if err := RunAutoMigrations(db); err != nil {
			return nil, err
		}
	} else {
		log.Println("[database] DB_AUTO_MIGRATE=false: melewati seluruh operasi migrasi schema dan seeding startup")
	}

	return db, nil
}

// RunAutoMigrations menjalankan seluruh operasi inisialisasi ekstensi, AutoMigrate, index/constraint,
// default backfill, dan seeding kategori. Hanya dipanggil ketika DB_AUTO_MIGRATE=true.
func RunAutoMigrations(db *gorm.DB) error {
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`).Error; err != nil {
		return fmt.Errorf("gagal mengaktifkan ekstensi uuid-ossp: %w", err)
	}
	err := db.AutoMigrate(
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
		return fmt.Errorf("gagal melakukan migrasi database: %w", err)
	}
	if err := ensureInvitationUniqueIndex(db); err != nil {
		return fmt.Errorf("gagal membuat unique index undangan: %w", err)
	}
	if err := ensureNotificationSchema(db); err != nil {
		return fmt.Errorf("gagal membuat schema notifikasi: %w", err)
	}
	if err := ensurePeriodStartDayDefaults(db); err != nil {
		return fmt.Errorf("gagal memastikan default tanggal mulai periode: %w", err)
	}
	if err := ensureRefreshTokenSchema(db); err != nil {
		return fmt.Errorf("gagal memastikan schema refresh token: %w", err)
	}
	if err := ensureAccountSchema(db); err != nil {
		return fmt.Errorf("gagal memastikan schema akun: %w", err)
	}
	if err := ensureTransferSchema(db); err != nil {
		return fmt.Errorf("gagal memastikan schema transfer: %w", err)
	}
	seedCategories(db)
	return nil
}

func ensureTransferSchema(db *gorm.DB) error {
	if err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_transactions_transfer_id
		ON transactions (transfer_id)
		WHERE transfer_id IS NOT NULL;
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		WITH paired AS (
			SELECT DISTINCT ON (e.id)
				e.id AS expense_id,
				i.id AS income_id,
				uuid_generate_v4() AS new_transfer_id
			FROM transactions e
			JOIN transactions i
			  ON i.is_transfer = TRUE
			 AND i.transfer_id IS NULL
			 AND i.type = 'income'
			 AND i.created_by_user_id = e.created_by_user_id
			 AND i.total_amount = e.total_amount
			 AND ABS(EXTRACT(EPOCH FROM (e.date - i.date))) <= 2
			 AND ABS(EXTRACT(EPOCH FROM (e.created_at - i.created_at))) <= 10
			 AND LOWER(TRIM(REGEXP_REPLACE(e.title, '\s*\(Transfer (Out|In)\)\s*$', '', 'i')))
			   = LOWER(TRIM(REGEXP_REPLACE(i.title, '\s*\(Transfer (Out|In)\)\s*$', '', 'i')))
			WHERE e.is_transfer = TRUE
			  AND e.transfer_id IS NULL
			  AND e.type = 'expense'
			ORDER BY e.id, ABS(EXTRACT(EPOCH FROM (e.created_at - i.created_at))) ASC
		),
		dedup_paired AS (
			SELECT DISTINCT ON (income_id)
				expense_id,
				income_id,
				new_transfer_id
			FROM paired
			ORDER BY income_id, expense_id
		)
		UPDATE transactions t
		SET transfer_id = p.new_transfer_id
		FROM dedup_paired p
		WHERE t.id IN (p.expense_id, p.income_id)
		  AND t.transfer_id IS NULL;
	`).Error
}

func ensureAccountSchema(db *gorm.DB) error {
	if err := db.Exec(`
		ALTER TABLE accounts
		DROP CONSTRAINT IF EXISTS uni_accounts_number;
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		DROP INDEX IF EXISTS idx_accounts_number;
	`).Error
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
