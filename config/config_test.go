package config

import (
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
