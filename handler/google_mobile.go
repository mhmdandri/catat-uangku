package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const mobileReturn = "natakas://oauth"

type mobileGrant struct {
	challenge, code string
	remember        bool
	expires         time.Time
}

// Only a short-lived ticket goes through the browser. The app retains the verifier.
var grants = struct {
	sync.Mutex
	entries map[string]mobileGrant
}{entries: make(map[string]mobileGrant)}

func validMobileChallenge(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func mobileChallenge(state string) string {
	parts := strings.Split(state, ".")
	if len(parts) != 3 || parts[0] != "mobile" || !validMobileChallenge(parts[1]) {
		return ""
	}
	return parts[1]
}
func saveMobileGrant(challenge, code string, remember bool) string {
	ticket := uuid.NewString()
	grants.Lock()
	defer grants.Unlock()
	now := time.Now()
	for key, g := range grants.entries {
		if !now.Before(g.expires) {
			delete(grants.entries, key)
		}
	}
	if len(grants.entries) >= 1024 {
		return ""
	}
	grants.entries[ticket] = mobileGrant{challenge, code, remember, now.Add(time.Minute)}
	return ticket
}
func redeemMobileGrant(ticket, verifier string) (mobileGrant, bool) {
	digest := sha256.Sum256([]byte(verifier))
	grants.Lock()
	defer grants.Unlock()
	g, ok := grants.entries[ticket]
	if !ok || !time.Now().Before(g.expires) || hex.EncodeToString(digest[:]) != g.challenge {
		return mobileGrant{}, false
	}
	delete(grants.entries, ticket)
	return g, true
}
func (h *authHandler) GoogleMobileExchange(c *gin.Context) {
	var req struct {
		Ticket   string `json:"ticket" binding:"required,uuid4"`
		Verifier string `json:"verifier" binding:"required,len=64"`
	}
	if c.ShouldBindJSON(&req) != nil {
		c.JSON(400, gin.H{"error": "Permintaan tidak valid"})
		return
	}
	g, ok := redeemMobileGrant(req.Ticket, req.Verifier)
	if !ok {
		c.JSON(401, gin.H{"error": "Sesi Google kedaluwarsa. Silakan masuk kembali."})
		return
	}
	result, err := h.authService.GoogleCallback(c.Request.Context(), g.code, g.remember)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	finishGoogle(c, result, g.remember, "")
}
