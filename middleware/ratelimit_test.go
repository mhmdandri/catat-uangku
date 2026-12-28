package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRateLimiterEnforcesLimitAndRetryAfterWithoutAccountEnumeration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewRateLimiter(RateLimitConfig{
		Requests:   2,
		Window:     time.Minute,
		MaxEntries: 100,
	})
	defer limiter.Stop()

	r := gin.New()
	_ = r.SetTrustedProxies([]string{"127.0.0.1"})
	r.POST("/login", limiter.Middleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"email":"a@example.com"}`))
		req.RemoteAddr = "203.0.113.10:12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	// 3rd request must return 429 + Retry-After
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"email":"a@example.com"}`))
	req.RemoteAddr = "203.0.113.10:12345"
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd request expected 429, got %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	// Spoofed X-Forwarded-For from untrusted remote IP must NOT bypass limit
	spoofReq := httptest.NewRequest(http.MethodPost, "/login", bytes.NewBufferString(`{"email":"a@example.com"}`))
	spoofReq.RemoteAddr = "203.0.113.10:12345"
	spoofReq.Header.Set("X-Forwarded-For", "198.51.100.99")
	spoofRec := httptest.NewRecorder()
	r.ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusTooManyRequests {
		t.Fatalf("spoofed X-Forwarded-For bypassed rate limit! got %d", spoofRec.Code)
	}
}

func TestRateLimiterCompositeIPAndEmailKeyPreservesBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewRateLimiter(RateLimitConfig{
		Requests:   1,
		Window:     time.Minute,
		MaxEntries: 100,
		KeyFunc:    CompositeIPAndEmailKey,
	})
	defer limiter.Stop()

	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	var receivedBody string
	r.POST("/forgot", limiter.Middleware(), func(c *gin.Context) {
		var payload struct {
			Email string `json:"email"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		receivedBody = payload.Email
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	req1 := httptest.NewRequest(http.MethodPost, "/forgot", bytes.NewBufferString(`{"email":"User@Example.com"}`))
	req1.Header.Set("Content-Type", "application/json")
	req1.RemoteAddr = "198.51.100.1:4444"
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK || receivedBody != "User@Example.com" {
		t.Fatalf("expected 200 and intact JSON body, got status=%d email=%q", rec1.Code, receivedBody)
	}

	// Same email case-insensitive from same IP -> 429
	req2 := httptest.NewRequest(http.MethodPost, "/forgot", bytes.NewBufferString(`{"email":"user@example.com"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.RemoteAddr = "198.51.100.1:4444"
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on duplicate email key, got %d", rec2.Code)
	}

	// Different email from same IP still allowed under email-composite bucket
	req3 := httptest.NewRequest(http.MethodPost, "/forgot", bytes.NewBufferString(`{"email":"other@example.com"}`))
	req3.Header.Set("Content-Type", "application/json")
	req3.RemoteAddr = "198.51.100.1:4444"
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for different email, got %d", rec3.Code)
	}
}

func TestRateLimiterBoundsMemory(t *testing.T) {
	limiter := NewRateLimiter(RateLimitConfig{
		Requests:   5,
		Window:     time.Minute,
		MaxEntries: 10,
	})
	defer limiter.Stop()

	for i := 0; i < 50; i++ {
		limiter.Allow("ip-" + string(rune('a'+i%26)) + "-" + time.Now().Format("150405.000000000"))
	}
	if n := limiter.Size(); n > 10 {
		t.Fatalf("limiter size %d exceeded maxEntries 10", n)
	}
}
