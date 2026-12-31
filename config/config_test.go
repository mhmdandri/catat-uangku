package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLoadConfigDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("APP_PORT", "")
	t.Setenv("COOKIE_DOMAIN", "")
	t.Setenv("COOKIE_SECURE", "")
	t.Setenv("COOKIE_SAMESITE", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("FRONTEND_URL", "")

	LoadConfig()

	if Cfg.AppEnv != "development" {
		t.Fatalf("expected AppEnv development, got %q", Cfg.AppEnv)
	}
	if Cfg.AppPort != ":8080" {
		t.Fatalf("expected AppPort :8080, got %q", Cfg.AppPort)
	}
	if Cfg.CookieSecure {
		t.Fatalf("expected CookieSecure false in development")
	}
	if Cfg.CookieDomain != "" {
		t.Fatalf("expected empty CookieDomain, got %q", Cfg.CookieDomain)
	}
	if !reflect.DeepEqual(Cfg.CORSAllowedOrigins, []string{"http://localhost:3000"}) {
		t.Fatalf("unexpected default CORSAllowedOrigins: %#v", Cfg.CORSAllowedOrigins)
	}
}

func TestLoadConfigCustomAndOverrides(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_PORT", "9090")
	t.Setenv("COOKIE_DOMAIN", ".example.com")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("COOKIE_SAMESITE", "Lax")
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://app.example.com/ , https://admin.example.com ")

	LoadConfig()

	if Cfg.AppEnv != "production" {
		t.Fatalf("expected AppEnv production, got %q", Cfg.AppEnv)
	}
	if Cfg.AppPort != ":9090" {
		t.Fatalf("expected AppPort :9090, got %q", Cfg.AppPort)
	}
	if Cfg.CookieSecure {
		t.Fatalf("expected CookieSecure false when COOKIE_SECURE=false overrides production default")
	}
	if Cfg.CookieDomain != ".example.com" {
		t.Fatalf("expected CookieDomain .example.com, got %q", Cfg.CookieDomain)
	}
	if Cfg.CookieSameSite != "lax" {
		t.Fatalf("expected CookieSameSite lax, got %q", Cfg.CookieSameSite)
	}
	wantOrigins := []string{"https://app.example.com", "https://admin.example.com"}
	if !reflect.DeepEqual(Cfg.CORSAllowedOrigins, wantOrigins) {
		t.Fatalf("expected CORSAllowedOrigins %#v, got %#v", wantOrigins, Cfg.CORSAllowedOrigins)
	}
}

func TestLoadConfigEnvLocalPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_HOST=catat-db\nDB_PORT=15432\nJWT_SECRET=base-secret\n"), 0600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("DB_HOST=127.0.0.1\n"), 0600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}

	for _, key := range []string{"DB_HOST", "DB_PORT", "JWT_SECRET"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	t.Setenv("DB_PORT", "25432") // existing process env must still take precedence
	t.Chdir(dir)

	LoadConfig()

	if Cfg.DBHost != "127.0.0.1" {
		t.Fatalf("expected .env.local DB_HOST=127.0.0.1, got %q", Cfg.DBHost)
	}
	if Cfg.DBPort != "25432" {
		t.Fatalf("expected process env DB_PORT=25432 to take precedence, got %q", Cfg.DBPort)
	}
	if Cfg.JWTSecret != "base-secret" {
		t.Fatalf("expected .env fallback JWT_SECRET=base-secret, got %q", Cfg.JWTSecret)
	}
}

func TestLoadConfigGoogleOAuthDefaultsAndTrim(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("APP_PORT", "8090")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.catatuangku.test/")
	t.Setenv("GOOGLE_CLIENT_ID", "  client-id-123  ")
	t.Setenv("GOOGLE_CLIENT_SECRET", "  secret-456  ")
	t.Setenv("GOOGLE_REDIRECT_URL", "")
	t.Setenv("FRONTEND_REDIRECT_URL", "")
	t.Setenv("BACKEND_URL", "")
	t.Setenv("FRONTEND_URL", "")

	LoadConfig()

	if Cfg.GoogleClientID != "client-id-123" {
		t.Fatalf("expected trimmed GoogleClientID, got %q", Cfg.GoogleClientID)
	}
	if Cfg.GoogleClientSecret != "secret-456" {
		t.Fatalf("expected trimmed GoogleClientSecret, got %q", Cfg.GoogleClientSecret)
	}
	if Cfg.GoogleRedirectURL != "http://localhost:8090/api/v1/auth/google/callback" {
		t.Fatalf("unexpected default GoogleRedirectURL: %q", Cfg.GoogleRedirectURL)
	}
	if Cfg.FrontendRedirectURL != "https://app.catatuangku.test/auth/callback" {
		t.Fatalf("unexpected default FrontendRedirectURL: %q", Cfg.FrontendRedirectURL)
	}
}

func TestLoadConfigGoogleOAuthProductionRequiresExplicitRedirect(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("GOOGLE_REDIRECT_URL", "")
	t.Setenv("BACKEND_URL", "")

	LoadConfig()

	if Cfg.GoogleRedirectURL != "" {
		t.Fatalf("expected empty GoogleRedirectURL in production when unset, got %q", Cfg.GoogleRedirectURL)
	}
}

func TestLoadConfigProductionIgnoresDevEnvLocal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_HOST=base-db\nJWT_SECRET=base-secret\n"), 0600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.local"), []byte("DB_HOST=localhost\n"), 0600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.production"), []byte("DB_HOST=catat-db\n"), 0600); err != nil {
		t.Fatalf("write .env.production: %v", err)
	}

	for _, key := range []string{"DB_HOST", "JWT_SECRET"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	t.Setenv("APP_ENV", "production")
	t.Chdir(dir)

	LoadConfig()

	if Cfg.AppEnv != "production" {
		t.Fatalf("expected AppEnv production, got %q", Cfg.AppEnv)
	}
	if Cfg.DBHost != "catat-db" {
		t.Fatalf("expected .env.production DB_HOST=catat-db (not .env.local), got %q", Cfg.DBHost)
	}
	if Cfg.JWTSecret != "base-secret" {
		t.Fatalf("expected .env fallback JWT_SECRET=base-secret, got %q", Cfg.JWTSecret)
	}
}

func TestLoadConfigDevelopmentLoadsEnvDevelopment(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_HOST=base-db\nDB_PORT=5432\n"), 0600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.development"), []byte("DB_HOST=127.0.0.1\nDB_PORT=15432\n"), 0600); err != nil {
		t.Fatalf("write .env.development: %v", err)
	}

	for _, key := range []string{"APP_ENV", "DB_HOST", "DB_PORT"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	t.Chdir(dir)

	LoadConfig()

	if Cfg.AppEnv != "development" {
		t.Fatalf("expected AppEnv development, got %q", Cfg.AppEnv)
	}
	if Cfg.DBHost != "127.0.0.1" {
		t.Fatalf("expected .env.development DB_HOST=127.0.0.1, got %q", Cfg.DBHost)
	}
	if Cfg.DBPort != "15432" {
		t.Fatalf("expected .env.development DB_PORT=15432, got %q", Cfg.DBPort)
	}
}

func TestLoadConfigCORSFallsBackToFrontendURL(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("FRONTEND_URL", "https://uangku.mohaproject.tech/")

	LoadConfig()

	want := []string{"https://uangku.mohaproject.tech"}
	if !reflect.DeepEqual(Cfg.CORSAllowedOrigins, want) {
		t.Fatalf("expected CORSAllowedOrigins %#v, got %#v", want, Cfg.CORSAllowedOrigins)
	}
}

func TestLoadConfigDBAutoMigrateDefaultsAndStrictParsing(t *testing.T) {
	cases := []struct {
		name      string
		appEnv    string
		rawVal    string
		wantVal   bool
		wantError bool
	}{
		{
			name:      "production unset defaults to false",
			appEnv:    "production",
			rawVal:    "",
			wantVal:   false,
			wantError: false,
		},
		{
			name:      "development unset fails closed to false",
			appEnv:    "development",
			rawVal:    "",
			wantVal:   false,
			wantError: false,
		},
		{
			name:      "development explicit true",
			appEnv:    "development",
			rawVal:    "true",
			wantVal:   true,
			wantError: false,
		},
		{
			name:      "explicit TRUE uppercase with whitespace",
			appEnv:    "development",
			rawVal:    "  TRUE  ",
			wantVal:   true,
			wantError: false,
		},
		{
			name:      "production explicit false",
			appEnv:    "production",
			rawVal:    "false",
			wantVal:   false,
			wantError: false,
		},
		{
			name:      "production explicit true allowed for planned migration",
			appEnv:    "production",
			rawVal:    "true",
			wantVal:   true,
			wantError: false,
		},
		{
			name:      "invalid value fails closed and returns error",
			appEnv:    "production",
			rawVal:    "flase",
			wantVal:   false,
			wantError: true,
		},
		{
			name:      "numeric ambiguous value rejected",
			appEnv:    "development",
			rawVal:    "1",
			wantVal:   false,
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.appEnv)
			t.Setenv("DB_AUTO_MIGRATE", tc.rawVal)
			t.Setenv("DB_CONNECT_MAX_RETRIES", "")
			t.Setenv("DB_CONNECT_RETRY_DELAY", "")

			cfg, err := LoadConfigE()
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error for DB_AUTO_MIGRATE=%q, got nil", tc.rawVal)
				}
				if cfg != nil && cfg.DBAutoMigrate {
					t.Fatalf("expected fail-closed DBAutoMigrate=false on error, got true")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.DBAutoMigrate != tc.wantVal {
				t.Fatalf("expected DBAutoMigrate=%v, got %v", tc.wantVal, cfg.DBAutoMigrate)
			}
		})
	}
}

func TestLoadConfigDBConnectRetryDefaultsAndValidation(t *testing.T) {
	t.Run("defaults when unset", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("DB_AUTO_MIGRATE", "false")
		t.Setenv("DB_CONNECT_MAX_RETRIES", "")
		t.Setenv("DB_CONNECT_RETRY_DELAY", "")

		cfg, err := LoadConfigE()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.DBConnectMaxRetries != 10 {
			t.Fatalf("expected default DBConnectMaxRetries=10, got %d", cfg.DBConnectMaxRetries)
		}
		if cfg.DBConnectRetryDelay != 2*time.Second {
			t.Fatalf("expected default DBConnectRetryDelay=2s, got %v", cfg.DBConnectRetryDelay)
		}
	})

	t.Run("custom valid values", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("DB_AUTO_MIGRATE", "false")
		t.Setenv("DB_CONNECT_MAX_RETRIES", "15")
		t.Setenv("DB_CONNECT_RETRY_DELAY", "500ms")

		cfg, err := LoadConfigE()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.DBConnectMaxRetries != 15 {
			t.Fatalf("expected DBConnectMaxRetries=15, got %d", cfg.DBConnectMaxRetries)
		}
		if cfg.DBConnectRetryDelay != 500*time.Millisecond {
			t.Fatalf("expected DBConnectRetryDelay=500ms, got %v", cfg.DBConnectRetryDelay)
		}
	})

	t.Run("invalid max retries returns error", func(t *testing.T) {
		t.Setenv("DB_AUTO_MIGRATE", "false")
		t.Setenv("DB_CONNECT_MAX_RETRIES", "0")
		t.Setenv("DB_CONNECT_RETRY_DELAY", "")

		if _, err := LoadConfigE(); err == nil {
			t.Fatalf("expected error for DB_CONNECT_MAX_RETRIES=0, got nil")
		}
	})

	t.Run("invalid retry delay returns error", func(t *testing.T) {
		t.Setenv("DB_AUTO_MIGRATE", "false")
		t.Setenv("DB_CONNECT_MAX_RETRIES", "")
		t.Setenv("DB_CONNECT_RETRY_DELAY", "not-a-duration")

		if _, err := LoadConfigE(); err == nil {
			t.Fatalf("expected error for invalid DB_CONNECT_RETRY_DELAY, got nil")
		}
	})
}

func TestLoadConfigParallelDomainNatakasHostOnlyCookie(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DB_AUTO_MIGRATE", "false")
	t.Setenv("DB_CONNECT_MAX_RETRIES", "")
	t.Setenv("DB_CONNECT_RETRY_DELAY", "")
	t.Setenv("FRONTEND_URL", "https://natakas.my.id")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://natakas.my.id")
	t.Setenv("BACKEND_URL", "https://natakas.my.id")
	t.Setenv("GOOGLE_REDIRECT_URL", "")
	t.Setenv("FRONTEND_REDIRECT_URL", "")
	t.Setenv("COOKIE_DOMAIN", "   ")
	t.Setenv("COOKIE_SECURE", "")
	t.Setenv("JWT_ISSUER", "catat-uangku")
	t.Setenv("JWT_AUDIENCE", "catat-uangku")

	cfg, err := LoadConfigE()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DBAutoMigrate {
		t.Fatalf("expected DBAutoMigrate=false in production")
	}
	if cfg.CookieDomain != "" {
		t.Fatalf("expected empty CookieDomain for host-only cookies, got %q", cfg.CookieDomain)
	}
	if !cfg.CookieSecure {
		t.Fatalf("expected CookieSecure=true by default in production")
	}
	if cfg.GoogleRedirectURL != "https://natakas.my.id/api/v1/auth/google/callback" {
		t.Fatalf("unexpected GoogleRedirectURL: %q", cfg.GoogleRedirectURL)
	}
	if cfg.FrontendRedirectURL != "https://natakas.my.id/auth/callback" {
		t.Fatalf("unexpected FrontendRedirectURL: %q", cfg.FrontendRedirectURL)
	}
	if !reflect.DeepEqual(cfg.CORSAllowedOrigins, []string{"https://natakas.my.id"}) {
		t.Fatalf("unexpected CORSAllowedOrigins: %#v", cfg.CORSAllowedOrigins)
	}
	if cfg.JWTIssuer != "catat-uangku" || cfg.JWTAudience != "catat-uangku" {
		t.Fatalf("expected existing JWT issuer/audience preserved, got %q / %q", cfg.JWTIssuer, cfg.JWTAudience)
	}
}
