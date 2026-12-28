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
	TrustedProxies     []string
	EnableSwagger      bool

	GoogleClientID      string
	GoogleClientSecret  string
	GoogleRedirectURL   string
	FrontendRedirectURL string

	NataAIAPIKey          string
	NataAIBaseURL         string
	NataAIModel           string
	NataAIMaxTokens       int
	NataAIRateLimitPerMin int
}

var Cfg *Config

// LoadConfig memuat konfigurasi aplikasi berdasarkan APP_ENV:
// - production: process env > .env.production.local > .env.production > .env
// - development (default): process env > .env.development.local > .env.local > .env.development > .env
func LoadConfig() {
	initialEnv := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	var envFiles []string
	switch initialEnv {
	case "production":
		envFiles = []string{".env.production.local", ".env.production", ".env"}
	case "", "development":
		envFiles = []string{".env.development.local", ".env.local", ".env.development", ".env"}
	default:
		envFiles = []string{".env." + initialEnv + ".local", ".env.local", ".env." + initialEnv, ".env"}
	}

	loadedAny := false
	for _, filename := range envFiles {
		if err := godotenv.Load(filename); err == nil {
			loadedAny = true
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Printf("gagal memuat %s: %v", filename, err)
		}
	}
	if !loadedAny {
		log.Println("file .env tidak ditemukan, menggunakan environment variables proses")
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

	corsAllowedOrigins := parseAllowedOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"), os.Getenv("FRONTEND_URL"))
	trustedProxies := parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"), appEnv)
	enableSwagger := appEnv != "production"
	if rawSwagger := strings.TrimSpace(os.Getenv("ENABLE_SWAGGER")); rawSwagger != "" {
		if parsed, parseErr := strconv.ParseBool(rawSwagger); parseErr == nil {
			enableSwagger = parsed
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

		CORSAllowedOrigins: corsAllowedOrigins,
		TrustedProxies:     trustedProxies,
		EnableSwagger:      enableSwagger,

		GoogleClientID:      strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret:  strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURL:   resolveGoogleRedirectURL(os.Getenv("GOOGLE_REDIRECT_URL"), appEnv, appPort),
		FrontendRedirectURL: resolveFrontendRedirectURL(os.Getenv("FRONTEND_REDIRECT_URL"), corsAllowedOrigins),

		NataAIAPIKey:          strings.TrimSpace(os.Getenv("NATA_AI_API_KEY")),
		NataAIBaseURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("NATA_AI_BASE_URL")), "/"),
		NataAIModel:           strings.TrimSpace(os.Getenv("NATA_AI_MODEL")),
		NataAIMaxTokens:       parsePositiveIntEnv("NATA_AI_MAX_TOKENS", 2048),
		NataAIRateLimitPerMin: parsePositiveIntEnv("NATA_AI_RATE_LIMIT_PER_MIN", 20),
	}
}

func parsePositiveIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		log.Printf("nilai %s tidak valid (%q), menggunakan default %d", key, raw, fallback)
		return fallback
	}
	return parsed
}

func resolveGoogleRedirectURL(raw, appEnv, appPort string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	if backendURL := strings.TrimRight(strings.TrimSpace(os.Getenv("BACKEND_URL")), "/"); backendURL != "" {
		return backendURL + "/api/v1/auth/google/callback"
	}
	if appEnv == "production" {
		return ""
	}
	hostPort := strings.TrimSpace(appPort)
	if hostPort == "" {
		hostPort = ":8080"
	}
	if strings.HasPrefix(hostPort, ":") {
		hostPort = "localhost" + hostPort
	} else if strings.HasPrefix(hostPort, "0.0.0.0:") {
		hostPort = "localhost:" + strings.TrimPrefix(hostPort, "0.0.0.0:")
	}
	return "http://" + hostPort + "/api/v1/auth/google/callback"
}

func resolveFrontendRedirectURL(raw string, corsAllowedOrigins []string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	base := strings.TrimSpace(os.Getenv("FRONTEND_URL"))
	if base == "" && len(corsAllowedOrigins) > 0 {
		base = corsAllowedOrigins[0]
	}
	if base == "" {
		base = "http://localhost:3000"
	}
	return strings.TrimRight(base, "/") + "/auth/callback"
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

func parseAllowedOrigins(raw, frontendURL string) []string {
	if strings.TrimSpace(raw) != "" {
		parts := strings.Split(raw, ",")
		origins := make([]string, 0, len(parts))
		for _, part := range parts {
			origin := strings.TrimRight(strings.TrimSpace(part), "/")
			if origin != "" {
				origins = append(origins, origin)
			}
		}
		if len(origins) > 0 {
			return origins
		}
	}
	if fallback := strings.TrimRight(strings.TrimSpace(frontendURL), "/"); fallback != "" {
		return []string{fallback}
	}
	return []string{"http://localhost:3000"}
}

func parseTrustedProxies(raw, appEnv string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		// Default aman: loopback + subnet private Docker (Nginx Proxy Manager & catat-frontend).
		// Tidak pernah mempercayai 0.0.0.0/0.
		if appEnv == "production" {
			return []string{"127.0.0.1", "::1", "172.16.0.0/12", "10.0.0.0/8", "192.168.0.0/16"}
		}
		return []string{"127.0.0.1", "::1"}
	}
	if strings.EqualFold(trimmed, "none") {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	proxies := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			proxies = append(proxies, v)
		}
	}
	return proxies
}
