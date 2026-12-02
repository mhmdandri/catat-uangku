package middleware

import (
	"catatan-keuangan/config"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCORSMiddlewareUsesConfiguredOrigins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })

	config.Cfg = &config.Config{
		CORSAllowedOrigins: []string{"https://app.catatuangku.id"},
	}

	r := gin.New()
	r.Use(CORSMiddleware())
	r.GET("/ping", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	reqAllowed := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqAllowed.Header.Set("Origin", "https://app.catatuangku.id")
	recAllowed := httptest.NewRecorder()
	r.ServeHTTP(recAllowed, reqAllowed)
	if got := recAllowed.Header().Get("Access-Control-Allow-Origin"); got != "https://app.catatuangku.id" {
		t.Fatalf("expected allowed origin header, got %q", got)
	}

	reqDenied := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqDenied.Header.Set("Origin", "https://evil.example.com")
	recDenied := httptest.NewRecorder()
	r.ServeHTTP(recDenied, reqDenied)
	if got := recDenied.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected no Access-Control-Allow-Origin for disallowed origin, got %q", got)
	}
}
