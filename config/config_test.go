package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
