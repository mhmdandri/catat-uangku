package handler

import (
	"catatan-keuangan/config"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSetAuthCookieConfigurable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })

	config.Cfg = &config.Config{
		AppEnv:         "production",
		CookieDomain:   ".catatuangku.test",
		CookieSecure:   true,
		CookieSameSite: "none",
	}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	setAuthCookie(c, "refresh_token", "tok123", 3600)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Domain != "catatuangku.test" && cookie.Domain != ".catatuangku.test" {
		t.Fatalf("unexpected cookie domain: %q", cookie.Domain)
	}
	if !cookie.Secure || !cookie.HttpOnly {
		t.Fatalf("expected Secure=true and HttpOnly=true, got Secure=%v HttpOnly=%v", cookie.Secure, cookie.HttpOnly)
	}
	if cookie.SameSite != http.SameSiteNoneMode {
		t.Fatalf("expected SameSiteNoneMode, got %v", cookie.SameSite)
	}
}

func TestSetAuthCookieSameSiteNoneFallsBackWhenInsecure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })

	config.Cfg = &config.Config{
		AppEnv:         "production",
		CookieDomain:   "",
		CookieSecure:   false,
		CookieSameSite: "none",
	}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	setAuthCookie(c, "access_token", "abc", 900)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	if cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected fallback to SameSiteLaxMode when CookieSecure=false, got %v", cookies[0].SameSite)
	}
	if cookies[0].Domain != "" {
		t.Fatalf("expected empty domain when CookieDomain is unset, got %q", cookies[0].Domain)
	}
}

func TestSetAuthCookieDefaultsToLaxWhenSecureUnsetSameSite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })

	config.Cfg = &config.Config{
		AppEnv:         "production",
		CookieDomain:   "",
		CookieSecure:   true,
		CookieSameSite: "",
	}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	setAuthCookie(c, "refresh_token", "tok", 3600)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	if cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected SameSiteLaxMode default even when CookieSecure=true, got %v", cookies[0].SameSite)
	}
	if !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("expected Secure=true and HttpOnly=true, got Secure=%v HttpOnly=%v", cookies[0].Secure, cookies[0].HttpOnly)
	}
}
