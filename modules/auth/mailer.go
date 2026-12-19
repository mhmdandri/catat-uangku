package auth

import (
	"bytes"
	"catatan-keuangan/config"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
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

type EmailVerificationMailer interface {
	SendEmailVerification(ctx context.Context, toEmail, userName, verifyURL string) error
}

type MailAPIMailer struct {
	apiURL     string
	apiKey     string
	fromEmail  string
	fromName   string
	httpClient *http.Client
}

type mailAPISendRequest struct {
	To        string `json:"to"`
	Subject   string `json:"subject"`
	Text      string `json:"text,omitempty"`
	HTML      string `json:"html,omitempty"`
	FromEmail string `json:"from_email,omitempty"`
	FromName  string `json:"from_name,omitempty"`
}

func NewMailAPIMailer() *MailAPIMailer {
	fromEmail := strings.TrimSpace(os.Getenv("MAIL_FROM_EMAIL"))
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(os.Getenv("MAIL_FROM"))
	}
	fromName := strings.TrimSpace(os.Getenv("MAIL_FROM_NAME"))
	if fromName == "" {
		fromName = "CatatUangku"
	}

	return &MailAPIMailer{
		apiURL:    strings.TrimSpace(os.Getenv("MAIL_API_URL")),
		apiKey:    strings.TrimSpace(os.Getenv("MAIL_API_KEY")),
		fromEmail: fromEmail,
		fromName:  fromName,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (m *MailAPIMailer) SendPasswordReset(ctx context.Context, toEmail, resetURL string) error {
	if m.apiURL == "" {
		// Mail service is not wired in this environment yet; avoid logging PII or tokens.
		log.Println("[auth] MAIL_API_URL belum dikonfigurasi; token reset password dibuat tanpa mengirim email")
		return nil
	}

	subject := "Reset Password CatatUangku"
	textBody := fmt.Sprintf(
		"Halo,\n\nKami menerima permintaan untuk mereset password akun CatatUangku Anda.\n\nKlik tautan berikut untuk membuat password baru (berlaku selama 30 menit):\n%s\n\nJika Anda tidak merasa meminta reset password, abaikan email ini.\n\nSalam,\nTim CatatUangku",
		resetURL,
	)
	escapedURL := html.EscapeString(resetURL)
	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Reset Password CatatUangku</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      Kami menerima permintaan untuk mereset password akun CatatUangku Anda. Klik tombol di bawah ini untuk membuat password baru. Tautan ini berlaku selama <strong>30 menit</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#2563eb;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Reset Password</a>
    </p>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 20px;font-size:12px;word-break:break-all;color:#2563eb;">%s</p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak meminta reset password, abaikan email ini. Password akun Anda tetap aman.</p>
  </div>
</body>
</html>`, escapedURL, escapedURL)

	return m.sendEmail(ctx, toEmail, subject, textBody, htmlBody)
}

func (m *MailAPIMailer) SendEmailVerification(ctx context.Context, toEmail, userName, verifyURL string) error {
	if m.apiURL == "" {
		log.Println("[auth] MAIL_API_URL belum dikonfigurasi; token verifikasi email dibuat tanpa mengirim email")
		return nil
	}

	displayName := strings.TrimSpace(userName)
	if displayName == "" {
		displayName = "Pengguna"
	}

	subject := "Verifikasi Email CatatUangku"
	textBody := fmt.Sprintf(
		"Halo %s,\n\nTerima kasih telah mendaftar di CatatUangku!\n\nKlik tautan berikut untuk memverifikasi alamat email Anda (berlaku selama 24 jam):\n%s\n\nJika Anda tidak merasa mendaftar di CatatUangku, abaikan email ini.\n\nSalam,\nTim CatatUangku",
		displayName,
		verifyURL,
	)
	escapedName := html.EscapeString(displayName)
	escapedURL := html.EscapeString(verifyURL)
	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Verifikasi Email CatatUangku</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      Halo <strong>%s</strong>, terima kasih telah mendaftar di CatatUangku. Klik tombol di bawah ini untuk memverifikasi alamat email Anda dan mengaktifkan akun. Tautan ini berlaku selama <strong>24 jam</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#16a34a;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Verifikasi Email</a>
    </p>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 20px;font-size:12px;word-break:break-all;color:#16a34a;">%s</p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak merasa mendaftar di CatatUangku, silakan abaikan email ini.</p>
  </div>
</body>
</html>`, escapedName, escapedURL, escapedURL)

	return m.sendEmail(ctx, toEmail, subject, textBody, htmlBody)
}

func (m *MailAPIMailer) sendEmail(ctx context.Context, toEmail, subject, textBody, htmlBody string) error {
	payload := mailAPISendRequest{
		To:        toEmail,
		Subject:   subject,
		Text:      textBody,
		HTML:      htmlBody,
		FromEmail: m.fromEmail,
		FromName:  m.fromName,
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
		req.Header.Set("X-API-Key", m.apiKey)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("mail-api mengembalikan status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodySnippet)))
	}
	return nil
}

func frontendBaseURL() string {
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
	return strings.TrimRight(base, "/")
}

func buildResetPasswordURL(rawToken string) string {
	return fmt.Sprintf("%s/auth/reset-password?token=%s", frontendBaseURL(), url.QueryEscape(rawToken))
}

func buildVerifyEmailURL(rawToken string) string {
	return fmt.Sprintf("%s/auth/verify-email?token=%s", frontendBaseURL(), url.QueryEscape(rawToken))
}
