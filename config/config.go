package config

import (
	"errors"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	AppPort    string
	AppEnv     string
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	JWTSecret   string
	JWTIssuer   string
	JWTAudience string

	CookieDomain   string
	CookieSecure   bool
	CookieSameSite string

	CORSAllowedOrigins []string

	GoogleClientID      string
	GoogleClientSecret  string
	GoogleRedirectURL   string
	FrontendRedirectURL string
}

var Cfg *Config

// LoadConfig memuat konfigurasi aplikasi dari .env.local (jika ada), .env, dan environment variables.
func LoadConfig() {
	loadedAny := false
	if err := godotenv.Load(".env.local"); err == nil {
		loadedAny = true
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("gagal memuat .env.local: %v", err)
	}

	if err := godotenv.Load(); err == nil {
		loadedAny = true
	} else if !loadedAny {
		log.Println(".env tidak ada, silahkan cek kembali")
	}

	appEnv := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if appEnv == "" {
		appEnv = "development"
	}

	appPort := normalizePort(os.Getenv("APP_PORT"), ":8080")

	cookieSecure := appEnv == "production"
	if rawSecure := strings.TrimSpace(os.Getenv("COOKIE_SECURE")); rawSecure != "" {
		if parsed, parseErr := strconv.ParseBool(rawSecure); parseErr == nil {
			cookieSecure = parsed
		} else {
			log.Printf("nilai COOKIE_SECURE tidak valid (%q), menggunakan default %v", rawSecure, cookieSecure)
		}
	}

	Cfg = &Config{
		AppPort:    appPort,
		AppEnv:     appEnv,
		DBHost:     os.Getenv("DB_HOST"),
		DBPort:     os.Getenv("DB_PORT"),
		DBUser:     os.Getenv("DB_USER"),
		DBPassword: os.Getenv("DB_PASSWORD"),
		DBName:     os.Getenv("DB_NAME"),
		DBSSLMode:  os.Getenv("DB_SSLMODE"),

		JWTSecret:   os.Getenv("JWT_SECRET"),
		JWTIssuer:   os.Getenv("JWT_ISSUER"),
		JWTAudience: os.Getenv("JWT_AUDIENCE"),

		CookieDomain:   strings.TrimSpace(os.Getenv("COOKIE_DOMAIN")),
		CookieSecure:   cookieSecure,
		CookieSameSite: strings.ToLower(strings.TrimSpace(os.Getenv("COOKIE_SAMESITE"))),

		CORSAllowedOrigins: parseAllowedOrigins(os.Getenv("CORS_ALLOWED_ORIGINS")),

		GoogleClientID:      os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret:  os.Getenv("GOOGLE_CLIENT_SECRET"),
		GoogleRedirectURL:   os.Getenv("GOOGLE_REDIRECT_URL"),
		FrontendRedirectURL: os.Getenv("FRONTEND_REDIRECT_URL"),
	}
}

func normalizePort(raw, fallback string) string {
	port := strings.TrimSpace(raw)
	if port == "" {
		return fallback
	}
	if !strings.Contains(port, ":") {
		return ":" + port
	}
	return port
}

func parseAllowedOrigins(raw string) []string {
	defaultOrigins := []string{"http://localhost:3000"}
	if strings.TrimSpace(raw) == "" {
		return defaultOrigins
	}
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin != "" {
			origins = append(origins, origin)
		}
	}
	if len(origins) == 0 {
		return defaultOrigins
	}
	return origins
}
