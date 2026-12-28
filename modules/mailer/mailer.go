package mailer

import (
	"bytes"
	"catatan-keuangan/config"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var (
	// ErrMailerNotConfigured indicates MAIL_API_URL is empty in the current environment.
	ErrMailerNotConfigured = errors.New("mail-api belum dikonfigurasi")
)

type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

type GroupInvitationEmailParams struct {
	ToEmail        string
	GroupName      string
	InviterName    string
	Role           string
	InviteURL      string
	Token          string
	ExpiresAt      time.Time
	ExpiresInHours int
}

type GroupInvitationMailer interface {
	SendGroupInvitation(ctx context.Context, params GroupInvitationEmailParams) error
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
		fromName = "Natakas"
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

func (m *MailAPIMailer) IsConfigured() bool {
	return m != nil && strings.TrimSpace(m.apiURL) != ""
}

func (m *MailAPIMailer) SendPasswordReset(ctx context.Context, toEmail, resetURL string) error {
	if !m.IsConfigured() {
		log.Println("[auth] MAIL_API_URL belum dikonfigurasi; token reset password dibuat tanpa mengirim email")
		return nil
	}

	subject, textBody, htmlBody := buildPasswordResetEmail(resetURL)
	return m.Send(ctx, Message{
		To:      toEmail,
		Subject: subject,
		Text:    textBody,
		HTML:    htmlBody,
	})
}

func (m *MailAPIMailer) SendEmailVerification(ctx context.Context, toEmail, userName, verifyURL string) error {
	if !m.IsConfigured() {
		log.Println("[auth] MAIL_API_URL belum dikonfigurasi; token verifikasi email dibuat tanpa mengirim email")
		return nil
	}

	subject, textBody, htmlBody := buildEmailVerificationEmail(userName, verifyURL)
	return m.Send(ctx, Message{
		To:      toEmail,
		Subject: subject,
		Text:    textBody,
		HTML:    htmlBody,
	})
}

func (m *MailAPIMailer) SendEmailChangeVerification(ctx context.Context, toEmail, userName, verifyURL string) error {
	if !m.IsConfigured() {
		log.Println("[users] MAIL_API_URL belum dikonfigurasi; token perubahan email dibuat tanpa mengirim email")
		return nil
	}

	subject, textBody, htmlBody := buildEmailChangeVerificationEmail(userName, verifyURL)
	return m.Send(ctx, Message{
		To:      toEmail,
		Subject: subject,
		Text:    textBody,
		HTML:    htmlBody,
	})
}

func (m *MailAPIMailer) SendGroupInvitation(ctx context.Context, params GroupInvitationEmailParams) error {
	if !m.IsConfigured() {
		log.Println("[mailer] MAIL_API_URL belum dikonfigurasi; undangan grup dibuat tanpa mengirim email")
		return ErrMailerNotConfigured
	}

	subject, textBody, htmlBody := buildGroupInvitationEmail(params)
	return m.Send(ctx, Message{
		To:      strings.TrimSpace(params.ToEmail),
		Subject: subject,
		Text:    textBody,
		HTML:    htmlBody,
	})
}

func (m *MailAPIMailer) Send(ctx context.Context, msg Message) error {
	if !m.IsConfigured() {
		return ErrMailerNotConfigured
	}

	payload := mailAPISendRequest{
		To:        msg.To,
		Subject:   msg.Subject,
		Text:      msg.Text,
		HTML:      msg.HTML,
		FromEmail: m.fromEmail,
		FromName:  m.fromName,
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	const maxAttempts = 2
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		retryable, err := m.sendOnce(ctx, raw)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable || attempt == maxAttempts || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return lastErr
}

func (m *MailAPIMailer) sendOnce(ctx context.Context, raw []byte) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.apiURL, bytes.NewReader(raw))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.apiKey != "" {
		req.Header.Set("X-API-Key", m.apiKey)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		retryable := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
		return retryable, fmt.Errorf("mail-api mengembalikan status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodySnippet)))
	}
	return false, nil
}

func FrontendBaseURL() string {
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

func BuildGroupInvitationURL(token, groupID string) string {
	return fmt.Sprintf(
		"%s/dashboard/groups?accept_token=%s&group_id=%s",
		FrontendBaseURL(),
		url.QueryEscape(strings.TrimSpace(token)),
		url.QueryEscape(strings.TrimSpace(groupID)),
	)
}
