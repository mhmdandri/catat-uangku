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
	forgotEmail string
	forgotErr   error
	resetReq    auth.ResetPasswordRequest
	resetErr    error
}

func (s *stubAuthService) Login(auth.LoginRequest) (string, string, users.User, error) {
	return "", "", users.User{}, nil
}
func (s *stubAuthService) Refresh(string) (string, string, time.Time, users.User, error) {
	return "", "", time.Time{}, users.User{}, nil
}
func (s *stubAuthService) Me(uuid.UUID) (auth.MeResponse, error) { return auth.MeResponse{}, nil }
func (s *stubAuthService) Logout(string) error                   { return nil }
func (s *stubAuthService) Register(users.UserRequest) (users.User, error) {
	return users.User{}, nil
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
