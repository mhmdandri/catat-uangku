package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Action Turnstile yang dipasang di widget form auth.
const (
	TurnstileActionSignup = "signup"
	TurnstileActionLogin  = "login"
)

const (
	turnstileSiteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	turnstileMaxTokenLen   = 2048
	turnstileTimeout       = 10 * time.Second
)

// ErrTurnstileFailed dikembalikan untuk semua kegagalan verifikasi (fail-closed).
var ErrTurnstileFailed = errors.New("verifikasi keamanan gagal, silakan coba lagi")

type turnstileResponse struct {
	Success    bool     `json:"success"`
	Action     string   `json:"action"`
	Hostname   string   `json:"hostname"`
	ErrorCodes []string `json:"error-codes"`
}

// TurnstileVerifier memverifikasi token Cloudflare Turnstile via siteverify.
type TurnstileVerifier struct {
	Secret    string
	Hostnames map[string]struct{}
	Endpoint  string
	Client    *http.Client
}

// NewTurnstileVerifierFromEnv membaca TURNSTILE_SECRET_KEY dan TURNSTILE_HOSTNAMES.
func NewTurnstileVerifierFromEnv() *TurnstileVerifier {
	hosts := map[string]struct{}{}
	for _, h := range strings.Split(os.Getenv("TURNSTILE_HOSTNAMES"), ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			hosts[h] = struct{}{}
		}
	}
	return &TurnstileVerifier{
		Secret:    strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
		Hostnames: hosts,
		Endpoint:  turnstileSiteverifyURL,
		Client:    &http.Client{Timeout: turnstileTimeout},
	}
}

// Enabled bernilai false jika secret belum diset (mode dev lokal).
func (v *TurnstileVerifier) Enabled() bool {
	return v != nil && v.Secret != ""
}

// Verify mengikuti alur canonical siteverify Cloudflare:
// success == true, action sesuai, dan hostname masuk allowlist.
func (v *TurnstileVerifier) Verify(ctx context.Context, token, remoteIP, expectedAction string) error {
	if !v.Enabled() {
		return nil
	}
	if token == "" || len(token) > turnstileMaxTokenLen || len(v.Hostnames) == 0 {
		return ErrTurnstileFailed
	}

	form := url.Values{}
	form.Set("secret", v.Secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	ctx, cancel := context.WithTimeout(ctx, turnstileTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.Endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return ErrTurnstileFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: turnstileTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("turnstile: siteverify request error: %v", err)
		return ErrTurnstileFailed
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("turnstile: siteverify status %d", resp.StatusCode)
		return ErrTurnstileFailed
	}

	var result turnstileResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return ErrTurnstileFailed
	}

	_, hostOK := v.Hostnames[strings.ToLower(result.Hostname)]
	if !result.Success || result.Action != expectedAction || !hostOK {
		log.Printf("turnstile: rejected success=%t action=%q hostname=%q errors=%s",
			result.Success, result.Action, result.Hostname, fmt.Sprint(result.ErrorCodes))
		return ErrTurnstileFailed
	}
	return nil
}
