package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	DefaultMaxJSONBodyBytes      int64 = 1 << 20  // 1 MB untuk request JSON/API biasa
	DefaultMaxMultipartBodyBytes int64 = 30 << 20 // 30 MB untuk upload multipart (maks 5 file x 5MB + overhead)
)

// RequestBodyLimitMiddleware membatasi ukuran request body untuk mencegah memory/CPU exhaustion.
func RequestBodyLimitMiddleware(maxJSONBytes, maxMultipartBytes int64) gin.HandlerFunc {
	if maxJSONBytes <= 0 {
		maxJSONBytes = DefaultMaxJSONBodyBytes
	}
	if maxMultipartBytes <= 0 {
		maxMultipartBytes = DefaultMaxMultipartBodyBytes
	}
	return func(c *gin.Context) {
		if c.Request.Body == nil {
			c.Next()
			return
		}
		limit := maxJSONBytes
		ct := strings.ToLower(strings.TrimSpace(c.GetHeader("Content-Type")))
		if strings.HasPrefix(ct, "multipart/form-data") {
			limit = maxMultipartBytes
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
