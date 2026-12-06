package handler

import (
	"catatan-keuangan/config"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func isProd() bool {
	if config.Cfg != nil && config.Cfg.AppEnv != "" {
		return config.Cfg.AppEnv == "production"
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
}

func cookieDomain() string {
	if config.Cfg != nil {
		return config.Cfg.CookieDomain
	}
	return strings.TrimSpace(os.Getenv("COOKIE_DOMAIN"))
}

func cookieSecure() bool {
	if config.Cfg != nil {
		return config.Cfg.CookieSecure
	}
	if raw := strings.TrimSpace(os.Getenv("COOKIE_SECURE")); raw != "" {
		if val, err := strconv.ParseBool(raw); err == nil {
			return val
		}
	}
	return isProd()
}

func cookieSameSite() http.SameSite {
	raw := ""
	if config.Cfg != nil {
		raw = config.Cfg.CookieSameSite
	} else {
		raw = os.Getenv("COOKIE_SAMESITE")
	}

	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "strict":
		return http.SameSiteStrictMode
	case "lax":
		return http.SameSiteLaxMode
	case "none":
		// Browser menolak SameSite=None jika Secure=false
		if cookieSecure() {
			return http.SameSiteNoneMode
		}
		return http.SameSiteLaxMode
	}

	return http.SameSiteLaxMode
}

func setAuthCookie(c *gin.Context, name, value string, maxAge int) {
	setAuthCookieWithSameSite(c, name, value, maxAge, cookieSameSite())
}

func setAuthCookieWithSameSite(c *gin.Context, name, value string, maxAge int, sameSite http.SameSite) {
	c.SetSameSite(sameSite)
	c.SetCookie(
		name,
		value,
		maxAge,
		"/",
		cookieDomain(),
		cookieSecure(),
		true,
	)
}

func oauthCookieSameSite() http.SameSite {
	if cookieSameSite() == http.SameSiteNoneMode {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}
