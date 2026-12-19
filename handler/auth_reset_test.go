package handler

import (
	"bytes"
	"catatan-keuangan/modules/auth"
	"catatan-keuangan/modules/users"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubAuthService struct {
	loginErr    error
	forgotEmail string
	forgotErr   error
	resetReq    auth.ResetPasswordRequest
	resetErr    error
	verifyToken string
	verifyErr   error
	resendEmail string
	resendErr   error
}

func (s *stubAuthService) Login(auth.LoginRequest) (string, string, users.User, error) {
	return "", "", users.User{}, s.loginErr
}
func (s *stubAuthService) Refresh(string) (string, string, time.Time, users.User, error) {
	return "", "", time.Time{}, users.User{}, nil
}
func (s *stubAuthService) Me(uuid.UUID) (auth.MeResponse, error) { return auth.MeResponse{}, nil }
func (s *stubAuthService) Logout(string) error                   { return nil }
func (s *stubAuthService) Register(context.Context, users.UserRequest) (users.User, error) {
	return users.User{}, nil
}
func (s *stubAuthService) VerifyEmail(token string) error {
	s.verifyToken = token
	return s.verifyErr
}
func (s *stubAuthService) ResendVerificationEmail(_ context.Context, email string) error {
	s.resendEmail = email
	return s.resendErr
}
func (s *stubAuthService) ForgotPassword(_ context.Context, email string) error {
	s.forgotEmail = email
	return s.forgotErr
}
func (s *stubAuthService) ResetPassword(req auth.ResetPasswordRequest) error {
	s.resetReq = req
	return s.resetErr
}
func (s *stubAuthService) GoogleLoginURL(string) (string, error) { return "", nil }
func (s *stubAuthService) GoogleCallback(context.Context, string, bool) (auth.GoogleCallbackResult, error) {
	return auth.GoogleCallbackResult{}, nil
}
func (s *stubAuthService) GetGoogleSetupInfo(string) (auth.GoogleSetupInfoResponse, error) {
	return auth.GoogleSetupInfoResponse{}, nil
}
func (s *stubAuthService) CompleteGoogleSetup(string, auth.GoogleCompleteRequest) (string, string, bool, users.User, error) {
	return "", "", false, users.User{}, nil
}

func TestForgotAndResetPasswordHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &stubAuthService{}
	h := NewAuthHandler(svc)

	r := gin.New()
	r.POST("/auth/forgot-password", h.ForgotPassword)
	r.POST("/auth/reset-password", h.ResetPassword)

	reqForgot := httptest.NewRequest(http.MethodPost, "/auth/forgot-password", bytes.NewBufferString(`{"email":"budi@example.com"}`))
	reqForgot.Header.Set("Content-Type", "application/json")
	recForgot := httptest.NewRecorder()
	r.ServeHTTP(recForgot, reqForgot)
	if recForgot.Code != http.StatusOK || svc.forgotEmail != "budi@example.com" {
		t.Fatalf("unexpected forgot response code=%d email=%q", recForgot.Code, svc.forgotEmail)
	}

	reqReset := httptest.NewRequest(http.MethodPost, "/auth/reset-password", bytes.NewBufferString(`{"token":"tok","new_password":"secret123","confirm_password":"secret123"}`))
	reqReset.Header.Set("Content-Type", "application/json")
	recReset := httptest.NewRecorder()
	r.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusOK || svc.resetReq.Token != "tok" {
		t.Fatalf("unexpected reset response code=%d token=%q", recReset.Code, svc.resetReq.Token)
	}

	svc.resetErr = auth.ErrInvalidResetToken
	reqInvalid := httptest.NewRequest(http.MethodPost, "/auth/reset-password", bytes.NewBufferString(`{"token":"bad","new_password":"secret123","confirm_password":"secret123"}`))
	reqInvalid.Header.Set("Content-Type", "application/json")
	recInvalid := httptest.NewRecorder()
	r.ServeHTTP(recInvalid, reqInvalid)
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid reset token, got %d", recInvalid.Code)
	}
}

func TestEmailVerificationAndUnverifiedLoginHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &stubAuthService{}
	h := NewAuthHandler(svc)

	r := gin.New()
	r.POST("/auth/login", h.Login)
	r.POST("/auth/verify-email", h.VerifyEmail)
	r.POST("/auth/resend-verification", h.ResendVerification)

	// Unverified login returns 403 with EMAIL_NOT_VERIFIED
	svc.loginErr = auth.ErrEmailNotVerified
	reqLogin := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewBufferString(`{"email":"budi@example.com","password":"secret123"}`))
	reqLogin.Header.Set("Content-Type", "application/json")
	recLogin := httptest.NewRecorder()
	r.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unverified login, got %d body=%s", recLogin.Code, recLogin.Body.String())
	}

	// VerifyEmail success
	reqVerify := httptest.NewRequest(http.MethodPost, "/auth/verify-email", bytes.NewBufferString(`{"token":"verify-tok"}`))
	reqVerify.Header.Set("Content-Type", "application/json")
	recVerify := httptest.NewRecorder()
	r.ServeHTTP(recVerify, reqVerify)
	if recVerify.Code != http.StatusOK || svc.verifyToken != "verify-tok" {
		t.Fatalf("unexpected verify response code=%d token=%q", recVerify.Code, svc.verifyToken)
	}

	// VerifyEmail invalid
	svc.verifyErr = auth.ErrInvalidVerificationToken
	reqVerifyBad := httptest.NewRequest(http.MethodPost, "/auth/verify-email", bytes.NewBufferString(`{"token":"expired"}`))
	reqVerifyBad.Header.Set("Content-Type", "application/json")
	recVerifyBad := httptest.NewRecorder()
	r.ServeHTTP(recVerifyBad, reqVerifyBad)
	if recVerifyBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid verify token, got %d", recVerifyBad.Code)
	}

	// ResendVerification success
	reqResend := httptest.NewRequest(http.MethodPost, "/auth/resend-verification", bytes.NewBufferString(`{"email":"budi@example.com"}`))
	reqResend.Header.Set("Content-Type", "application/json")
	recResend := httptest.NewRecorder()
	r.ServeHTTP(recResend, reqResend)
	if recResend.Code != http.StatusOK || svc.resendEmail != "budi@example.com" {
		t.Fatalf("unexpected resend response code=%d email=%q", recResend.Code, svc.resendEmail)
	}

	// ResendVerification cooldown returns 429
	svc.resendErr = auth.ErrVerificationCooldown
	reqCooldown := httptest.NewRequest(http.MethodPost, "/auth/resend-verification", bytes.NewBufferString(`{"email":"budi@example.com"}`))
	reqCooldown.Header.Set("Content-Type", "application/json")
	recCooldown := httptest.NewRecorder()
	r.ServeHTTP(recCooldown, reqCooldown)
	if recCooldown.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 for resend cooldown, got %d", recCooldown.Code)
	}
}
