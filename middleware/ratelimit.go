package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	defaultMaxLimiterEntries = 50000
	maxPeekEmailBodyBytes    = 64 * 1024
)

type RateLimitConfig struct {
	Requests   int
	Burst      int
	Window     time.Duration
	MaxEntries int
	KeyFunc    func(c *gin.Context) string
}

type rateBucket struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

type RateLimiter struct {
	mu           sync.Mutex
	buckets      map[string]*rateBucket
	ratePerSec   float64
	burst        float64
	window       time.Duration
	maxEntries   int
	keyFunc      func(c *gin.Context) string
	stopCh       chan struct{}
	stopOnce     sync.Once
}

func NewRateLimiter(cfg RateLimitConfig) *RateLimiter {
	if cfg.Requests <= 0 {
		cfg.Requests = 10
	}
	if cfg.Window <= 0 {
		cfg.Window = time.Minute
	}
	burst := cfg.Burst
	if burst < cfg.Requests {
		burst = cfg.Requests
	}
	maxEntries := cfg.MaxEntries
	if maxEntries <= 0 {
		maxEntries = defaultMaxLimiterEntries
	}
	keyFn := cfg.KeyFunc
	if keyFn == nil {
		keyFn = IPKey
	}

	rl := &RateLimiter{
		buckets:    make(map[string]*rateBucket),
		ratePerSec: float64(cfg.Requests) / cfg.Window.Seconds(),
		burst:      float64(burst),
		window:     cfg.Window,
		maxEntries: maxEntries,
		keyFunc:    keyFn,
		stopCh:     make(chan struct{}),
	}

	go rl.cleanupLoop()
	return rl
}

func (rl *RateLimiter) Stop() {
	rl.stopOnce.Do(func() {
		close(rl.stopCh)
	})
}

func (rl *RateLimiter) Size() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.buckets)
}

func (rl *RateLimiter) cleanupLoop() {
	interval := rl.window
	if interval < time.Minute {
		interval = time.Minute
	}
	if interval > 5*time.Minute {
		interval = 5 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			rl.sweepExpired(time.Now())
		case <-rl.stopCh:
			return
		}
	}
}

func (rl *RateLimiter) sweepExpired(now time.Time) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	ttl := rl.window * 2
	if ttl < 2*time.Minute {
		ttl = 2 * time.Minute
	}
	for k, b := range rl.buckets {
		if now.Sub(b.lastSeen) > ttl {
			delete(rl.buckets, k)
		}
	}
}

// Allow mengembalikan (allowed, retryAfterSeconds).
func (rl *RateLimiter) Allow(key string) (bool, int) {
	if strings.TrimSpace(key) == "" {
		return true, 0
	}
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, exists := rl.buckets[key]
	if !exists {
		if len(rl.buckets) >= rl.maxEntries {
			rl.evictLocked(now)
		}
		rl.buckets[key] = &rateBucket{
			tokens:     rl.burst - 1,
			lastRefill: now,
			lastSeen:   now,
		}
		return true, 0
	}

	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(rl.burst, b.tokens+elapsed*rl.ratePerSec)
		b.lastRefill = now
	}
	b.lastSeen = now

	if b.tokens >= 1 {
		b.tokens -= 1
		return true, 0
	}

	needed := 1 - b.tokens
	retrySec := int(math.Ceil(needed / rl.ratePerSec))
	if retrySec < 1 {
		retrySec = 1
	}
	return false, retrySec
}

func (rl *RateLimiter) evictLocked(now time.Time) {
	ttl := rl.window * 2
	for k, b := range rl.buckets {
		if now.Sub(b.lastSeen) > ttl {
			delete(rl.buckets, k)
		}
	}
	if len(rl.buckets) < rl.maxEntries {
		return
	}
	// Evict oldest entry when still at capacity to keep memory strictly bounded.
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, b := range rl.buckets {
		if first || b.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.lastSeen
			first = false
		}
	}
	if oldestKey != "" {
		delete(rl.buckets, oldestKey)
	}
}

func (rl *RateLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := rl.keyFunc(c)
		if key == "" {
			c.Next()
			return
		}
		allowed, retryAfter := rl.Allow(key)
		if !allowed {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "terlalu banyak permintaan, silakan coba beberapa saat lagi",
			})
			return
		}
		c.Next()
	}
}

func IPKey(c *gin.Context) string {
	return "ip:" + strings.TrimSpace(c.ClientIP())
}

func UserIDKey(c *gin.Context) string {
	if val, ok := c.Get("userID"); ok {
		if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
			return "uid:" + strings.TrimSpace(s)
		}
	}
	return ""
}

func CompositeIPAndEmailKey(c *gin.Context) string {
	emailHash := peekNormalizedEmailHash(c)
	if emailHash == "" {
		return ""
	}
	return "ipe:" + strings.TrimSpace(c.ClientIP()) + ":" + emailHash
}

func EmailHashKey(c *gin.Context) string {
	emailHash := peekNormalizedEmailHash(c)
	if emailHash == "" {
		return ""
	}
	return "em:" + emailHash
}

func peekNormalizedEmailHash(c *gin.Context) string {
	if c.Request.Body == nil {
		return ""
	}
	ct := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Type")))
	if ct != "" && !strings.HasPrefix(ct, "application/json") {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxPeekEmailBodyBytes+1))
	if err != nil {
		return ""
	}
	// Restore request body agar handler berikutnya tetap dapat membaca JSON penuh.
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if len(raw) == 0 || len(raw) > maxPeekEmailBodyBytes {
		return ""
	}
	var payload struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	normalized := strings.TrimSpace(strings.ToLower(payload.Email))
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:16])
}
