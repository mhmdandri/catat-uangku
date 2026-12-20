package auth

import (
	"catatan-keuangan/modules/mailer"
	"context"
	"fmt"
	"net/url"
)

type PasswordResetMailer interface {
	SendPasswordReset(ctx context.Context, toEmail, resetURL string) error
}

type EmailVerificationMailer interface {
	SendEmailVerification(ctx context.Context, toEmail, userName, verifyURL string) error
}

type MailAPIMailer = mailer.MailAPIMailer

func NewMailAPIMailer() *MailAPIMailer {
	return mailer.NewMailAPIMailer()
}

func frontendBaseURL() string {
	return mailer.FrontendBaseURL()
}

func buildResetPasswordURL(rawToken string) string {
	return fmt.Sprintf("%s/auth/reset-password?token=%s", frontendBaseURL(), url.QueryEscape(rawToken))
}

func buildVerifyEmailURL(rawToken string) string {
	return fmt.Sprintf("%s/auth/verify-email?token=%s", frontendBaseURL(), url.QueryEscape(rawToken))
}
