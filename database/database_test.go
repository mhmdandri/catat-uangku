package database

import (
	"catatan-keuangan/config"
	"catatan-keuangan/modules/categories"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type recordedSQL struct {
	mu           sync.Mutex
	queries      []string
	pingAttempts int
	failPings    int
}

func (r *recordedSQL) addQuery(q string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queries = append(r.queries, q)
}

func (r *recordedSQL) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.queries))
	copy(out, r.queries)
	return out
}

func (r *recordedSQL) ping() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pingAttempts++
	if r.pingAttempts <= r.failPings {
		return errors.New("database starting up")
	}
	return nil
}

type fakePGDriver struct{}

var (
	fakeRecordersMu sync.Mutex
	fakeRecorders   = map[string]*recordedSQL{}
	fakeDriverOnce  sync.Once
)

func registerFakePGDriver() {
	fakeDriverOnce.Do(func() {
		sql.Register("natakas_fake_pg", &fakePGDriver{})
	})
}

func newFakePGSQLDB(t *testing.T, failPings int) (*sql.DB, *recordedSQL) {
	t.Helper()
	registerFakePGDriver()
	key := uuid.NewString()
	rec := &recordedSQL{failPings: failPings}
	fakeRecordersMu.Lock()
	fakeRecorders[key] = rec
	fakeRecordersMu.Unlock()
	t.Cleanup(func() {
		fakeRecordersMu.Lock()
		delete(fakeRecorders, key)
		fakeRecordersMu.Unlock()
	})
	db, err := sql.Open("natakas_fake_pg", key)
	if err != nil {
		t.Fatalf("open fake sql db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, rec
}

func (d *fakePGDriver) Open(name string) (driver.Conn, error) {
	fakeRecordersMu.Lock()
	rec := fakeRecorders[name]
	fakeRecordersMu.Unlock()
	if rec == nil {
		return nil, fmt.Errorf("unknown fake recorder %q", name)
	}
	return &fakePGConn{rec: rec}, nil
}

type fakePGConn struct {
	rec *recordedSQL
}

func (c *fakePGConn) Prepare(query string) (driver.Stmt, error) {
	return &fakePGStmt{rec: c.rec, query: query}, nil
}

func (c *fakePGConn) Close() error              { return nil }
func (c *fakePGConn) Begin() (driver.Tx, error) { return &fakePGTx{}, nil }
func (c *fakePGConn) Ping(ctx context.Context) error {
	return c.rec.ping()
}

func (c *fakePGConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.rec.addQuery(query)
	return driver.RowsAffected(1), nil
}

func (c *fakePGConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.rec.addQuery(query)
	lower := strings.ToLower(strings.TrimSpace(query))
	switch {
	case strings.Contains(lower, "select count(*)"):
		return &fakePGRows{cols: []string{"count"}, data: [][]driver.Value{{int64(0)}}}, nil
	case strings.Contains(lower, "current_database()"):
		return &fakePGRows{cols: []string{"current_database"}, data: [][]driver.Value{{"natakas_test"}}}, nil
	case strings.Contains(lower, "current_schema()"):
		return &fakePGRows{cols: []string{"current_schema"}, data: [][]driver.Value{{"public"}}}, nil
	case strings.Contains(lower, "returning"):
		return &fakePGRows{cols: []string{"id"}, data: [][]driver.Value{{uuid.NewString()}}}, nil
	default:
		return &fakePGRows{cols: []string{"id"}}, nil
	}
}

type fakePGTx struct{}

func (t *fakePGTx) Commit() error   { return nil }
func (t *fakePGTx) Rollback() error { return nil }

type fakePGStmt struct {
	rec   *recordedSQL
	query string
}

func (s *fakePGStmt) Close() error  { return nil }
func (s *fakePGStmt) NumInput() int { return -1 }
func (s *fakePGStmt) Exec(_ []driver.Value) (driver.Result, error) {
	s.rec.addQuery(s.query)
	return driver.RowsAffected(1), nil
}
func (s *fakePGStmt) Query(_ []driver.Value) (driver.Rows, error) {
	s.rec.addQuery(s.query)
	return &fakePGRows{cols: []string{"id"}}, nil
}

type fakePGRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *fakePGRows) Columns() []string { return r.cols }
func (r *fakePGRows) Close() error      { return nil }
func (r *fakePGRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	row := r.data[r.idx]
	r.idx++
	for i := range dest {
		if i < len(row) {
			dest[i] = row[i]
		}
	}
	return nil
}

func validTestDBConfig(autoMigrate bool) *config.Config {
	return &config.Config{
		AppEnv:              "production",
		DBHost:              "127.0.0.1",
		DBPort:              "5432",
		DBUser:              "natakas_test",
		DBPassword:          "secret",
		DBName:              "natakas_test",
		DBSSLMode:           "disable",
		DBAutoMigrate:       autoMigrate,
		DBConnectMaxRetries: 3,
		DBConnectRetryDelay: time.Millisecond,
	}
}

func TestBuildDSNValidation(t *testing.T) {
	if _, err := BuildDSN(nil); err == nil {
		t.Fatalf("expected error for nil config")
	}

	missingCases := []struct {
		name   string
		mutate func(*config.Config)
	}{
		{"missing DBHost", func(c *config.Config) { c.DBHost = "" }},
		{"missing DBPort", func(c *config.Config) { c.DBPort = "" }},
		{"missing DBUser", func(c *config.Config) { c.DBUser = "" }},
		{"missing DBName", func(c *config.Config) { c.DBName = "" }},
	}

	for _, tc := range missingCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validTestDBConfig(false)
			tc.mutate(cfg)
			if _, err := BuildDSN(cfg); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	cfg := validTestDBConfig(false)
	cfg.DBSSLMode = ""
	dsn, err := BuildDSN(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(dsn, "sslmode=disable") {
		t.Fatalf("expected default sslmode=disable in DSN, got %q", dsn)
	}
}

func TestInitDBAutoMigrateFalseSkipsAllMigrationsAndSeeding(t *testing.T) {
	sqlDB, rec := newFakePGSQLDB(t, 0)
	cfg := validTestDBConfig(false)

	db, err := InitDBWithOptions(cfg, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.New(postgres.Config{
				Conn:                 sqlDB,
				PreferSimpleProtocol: true,
			})
		},
		Sleep: func(time.Duration) {},
	})
	if err != nil {
		t.Fatalf("expected successful DB init with DB_AUTO_MIGRATE=false, got error: %v", err)
	}
	if db == nil {
		t.Fatalf("expected non-nil *gorm.DB")
	}

	executed := rec.snapshot()
	forbiddenPatterns := []string{
		"create extension",
		"create table",
		"alter table",
		"create index",
		"create unique index",
		"update invitations",
		"update user_profiles",
		"update groups",
		"update refresh_tokens",
		"uq_pending_invitation_group_email",
		"fk_notifications_user_id",
		"idx_notifications_",
		"idx_refresh_tokens_user_active",
		"idx_accounts_number",
		"uni_accounts_number",
		"insert into \"categories\"",
		"insert into categories",
	}

	for _, q := range executed {
		lower := strings.ToLower(q)
		for _, forbidden := range forbiddenPatterns {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("DB_AUTO_MIGRATE=false must NOT execute %q, but ran query: %s", forbidden, q)
			}
		}
	}

	// Pastikan koneksi DB tetap dapat dipakai untuk operasi CRUD dasar setelah startup.
	if err := db.Exec("SELECT 1").Error; err != nil {
		t.Fatalf("expected DB query to work when DB_AUTO_MIGRATE=false, got %v", err)
	}
}

func TestInitDBAutoMigrateTrueRunsAllMigrationAndSeedSteps(t *testing.T) {
	sqlDB, rec := newFakePGSQLDB(t, 0)
	cfg := validTestDBConfig(true)

	db, err := InitDBWithOptions(cfg, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.New(postgres.Config{
				Conn:                 sqlDB,
				PreferSimpleProtocol: true,
			})
		},
		Sleep: func(time.Duration) {},
	})
	if err != nil {
		t.Fatalf("expected successful DB init with DB_AUTO_MIGRATE=true, got error: %v", err)
	}
	if db == nil {
		t.Fatalf("expected non-nil *gorm.DB")
	}

	allSQL := strings.ToLower(strings.Join(rec.snapshot(), "\n"))
	requiredPatterns := []string{
		`create extension if not exists "uuid-ossp"`,
		"uq_pending_invitation_group_email",
		"fk_notifications_user_id",
		"idx_notifications_user_created",
		"idx_notifications_user_unread",
		"idx_notifications_user_entity",
		"update user_profiles",
		"update groups",
		"update refresh_tokens",
		"idx_refresh_tokens_user_active",
		"idx_accounts_number",
		"uni_accounts_number",
		"categories",
	}

	for _, pattern := range requiredPatterns {
		if !strings.Contains(allSQL, pattern) {
			t.Fatalf("expected DB_AUTO_MIGRATE=true to execute %q, but it was not recorded", pattern)
		}
	}
}

func TestInitDBRetriesUntilDatabaseReady(t *testing.T) {
	sqlDB, rec := newFakePGSQLDB(t, 2) // 2 ping pertama gagal, ke-3 sukses
	cfg := validTestDBConfig(false)
	cfg.DBConnectMaxRetries = 4

	sleeps := 0
	openAttempts := 0
	db, err := InitDBWithOptions(cfg, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			openAttempts++
			return postgres.New(postgres.Config{
				Conn:                 sqlDB,
				PreferSimpleProtocol: true,
			})
		},
		Sleep: func(time.Duration) { sleeps++ },
	})
	if err != nil {
		t.Fatalf("expected InitDB to succeed after transient failures, got: %v", err)
	}
	if db == nil {
		t.Fatalf("expected non-nil *gorm.DB")
	}
	if openAttempts != 3 {
		t.Fatalf("expected 3 open attempts, got %d", openAttempts)
	}
	if rec.pingAttempts < 3 {
		t.Fatalf("expected at least 3 ping attempts, got %d", rec.pingAttempts)
	}
	if sleeps != 2 {
		t.Fatalf("expected 2 backoff sleeps, got %d", sleeps)
	}
}

func TestInitDBFailsAfterMaxRetriesExceeded(t *testing.T) {
	sqlDB, rec := newFakePGSQLDB(t, 10)
	cfg := validTestDBConfig(false)
	cfg.DBConnectMaxRetries = 3

	sleeps := 0
	db, err := InitDBWithOptions(cfg, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.New(postgres.Config{
				Conn:                 sqlDB,
				PreferSimpleProtocol: true,
			})
		},
		Sleep: func(time.Duration) { sleeps++ },
	})
	if err == nil {
		t.Fatalf("expected error after exhausting DB retries, got nil")
	}
	if db != nil {
		t.Fatalf("expected nil *gorm.DB on connection failure")
	}
	if rec.pingAttempts != 3 {
		t.Fatalf("expected 3 ping attempts, got %d", rec.pingAttempts)
	}
	if sleeps != 2 {
		t.Fatalf("expected 2 backoff sleeps, got %d", sleeps)
	}
}

// TestInitDBIsolatedPostgresIntegration memverifikasi perilaku nyata terhadap PostgreSQL pengujian terisolasi.
// Set TEST_DATABASE_DSN ke database pengujian lokal terpisah (JANGAN pernah ke database production).
func TestInitDBIsolatedPostgresIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("set TEST_DATABASE_DSN ke database PostgreSQL pengujian terisolasi untuk menjalankan integration test")
	}

	adminDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("gagal koneksi ke TEST_DATABASE_DSN: %v", err)
	}

	schemaName := "test_migr_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := adminDB.Exec("CREATE SCHEMA " + schemaName).Error; err != nil {
		t.Fatalf("gagal membuat schema terisolasi %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schemaName + " CASCADE").Error
	})

	schemaDSN := dsn + " search_path=" + schemaName + ",public"

	// 1. Startup dengan DB_AUTO_MIGRATE=false pada schema kosong -> tidak boleh membuat tabel apa pun.
	cfgFalse := validTestDBConfig(false)
	dbFalse, err := InitDBWithOptions(cfgFalse, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.Open(schemaDSN)
		},
		Sleep: func(time.Duration) {},
	})
	if err != nil {
		t.Fatalf("InitDB(false) gagal: %v", err)
	}
	var tableCount int64
	if err := dbFalse.Raw(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ?`, schemaName).Scan(&tableCount).Error; err != nil {
		t.Fatalf("cek jumlah tabel: %v", err)
	}
	if tableCount != 0 {
		t.Fatalf("expected 0 tables when DB_AUTO_MIGRATE=false on empty schema, got %d", tableCount)
	}

	// 2. Startup dengan DB_AUTO_MIGRATE=true -> menginisialisasi seluruh tabel, index, dan seedCategories.
	cfgTrue := validTestDBConfig(true)
	dbTrue, err := InitDBWithOptions(cfgTrue, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.Open(schemaDSN)
		},
		Sleep: func(time.Duration) {},
	})
	if err != nil {
		t.Fatalf("InitDB(true) gagal: %v", err)
	}
	var catCountBefore int64
	if err := dbTrue.Model(&categories.Category{}).Count(&catCountBefore).Error; err != nil {
		t.Fatalf("hitung categories: %v", err)
	}
	if catCountBefore == 0 {
		t.Fatalf("expected seeded categories when DB_AUTO_MIGRATE=true, got 0")
	}

	// Hapus 1 kategori sistem untuk membuktikan startup berikutnya dengan DB_AUTO_MIGRATE=false TIDAK men-seed ulang.
	if err := dbTrue.Where("name = ? AND owner_user_id IS NULL", "Kopi & Snack").Delete(&categories.Category{}).Error; err != nil {
		t.Fatalf("hapus 1 kategori sentinel: %v", err)
	}
	var catCountAfterDelete int64
	if err := dbTrue.Model(&categories.Category{}).Count(&catCountAfterDelete).Error; err != nil {
		t.Fatalf("hitung categories setelah delete: %v", err)
	}

	// 3. Startup ulang dengan DB_AUTO_MIGRATE=false -> data & schema tidak berubah, CRUD tetap berfungsi.
	dbFalseExisting, err := InitDBWithOptions(cfgFalse, InitOptions{
		OpenDialector: func(_ string) gorm.Dialector {
			return postgres.Open(schemaDSN)
		},
		Sleep: func(time.Duration) {},
	})
	if err != nil {
		t.Fatalf("InitDB(false) pada schema existing gagal: %v", err)
	}
	var catCountAfterStartup int64
	if err := dbFalseExisting.Model(&categories.Category{}).Count(&catCountAfterStartup).Error; err != nil {
		t.Fatalf("hitung categories setelah startup false: %v", err)
	}
	if catCountAfterStartup != catCountAfterDelete {
		t.Fatalf("expected no seeding when DB_AUTO_MIGRATE=false (want %d, got %d)", catCountAfterDelete, catCountAfterStartup)
	}

	// 4. Verifikasi CRUD tetap bekerja normal saat DB_AUTO_MIGRATE=false.
	custom := categories.Category{Name: "CRUD Check", Type: "expense", Icon: "Tag"}
	if err := dbFalseExisting.Create(&custom).Error; err != nil {
		t.Fatalf("CRUD create gagal saat DB_AUTO_MIGRATE=false: %v", err)
	}
	if err := dbFalseExisting.Delete(&custom).Error; err != nil {
		t.Fatalf("CRUD delete gagal saat DB_AUTO_MIGRATE=false: %v", err)
	}
}
