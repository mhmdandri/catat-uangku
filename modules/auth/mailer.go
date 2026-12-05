package auth

import (
	"bytes"
	"catatan-keuangan/config"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type PasswordResetMailer interface {
	SendPasswordReset(ctx context.Context, toEmail, resetURL string) error
}

type MailAPIMailer struct {
	apiURL     string
	apiKey     string
	from       string
	httpClient *http.Client
}

func NewMailAPIMailer() *MailAPIMailer {
	return &MailAPIMailer{
		apiURL: strings.TrimSpace(os.Getenv("MAIL_API_URL")),
		apiKey: strings.TrimSpace(os.Getenv("MAIL_API_KEY")),
		from:   strings.TrimSpace(os.Getenv("MAIL_FROM")),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (m *MailAPIMailer) SendPasswordReset(ctx context.Context, toEmail, resetURL string) error {
	if m.apiURL == "" {
		// Mail service is not wired in this environment yet; avoid logging PII or tokens.
		log.Println("[auth] MAIL_API_URL belum dikonfigurasi; token reset password dibuat tanpa mengirim email")
		return nil
	}

	payload := map[string]string{
		"to":        toEmail,
		"subject":   "Reset Password CatatUangku",
		"reset_url": resetURL,
		"text":      fmt.Sprintf("Klik tautan berikut untuk mereset password Anda (berlaku 30 menit): %s", resetURL),
	}
	if m.from != "" {
		payload["from"] = m.from
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.apiURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiKey)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("mail-api mengembalikan status %d", resp.StatusCode)
	}
	return nil
}

func buildResetPasswordURL(rawToken string) string {
	base := strings.TrimSpace(os.Getenv("FRONTEND_URL"))
	if base == "" && config.Cfg != nil && strings.TrimSpace(config.Cfg.FrontendRedirectURL) != "" {
		if parsed, err := url.Parse(strings.TrimSpace(config.Cfg.FrontendRedirectURL)); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			base = parsed.Scheme + "://" + parsed.Host
		}
	}
	if base == "" && config.Cfg != nil && len(config.Cfg.CORSAllowedOrigins) > 0 {
		base = config.Cfg.CORSAllowedOrigins[0]
	}
	if base == "" {
		base = "http://localhost:3000"
	}
	base = strings.TrimRight(base, "/")
	return fmt.Sprintf("%s/auth/reset-password?token=%s", base, url.QueryEscape(rawToken))
}
