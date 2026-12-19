package handler

import (
	"bytes"
	"catatan-keuangan/config"
	"catatan-keuangan/modules/auth"
	"catatan-keuangan/modules/users"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubGoogleAuthService struct {
	loginURL     string
	loginErr     error
	callbackRes  auth.GoogleCallbackResult
	callbackErr  error
	setupInfo    auth.GoogleSetupInfoResponse
	setupInfoErr error
	completeReq  auth.GoogleCompleteRequest
	completeErr  error
	completeResp struct {
		access   string
		refresh  string
		remember bool
	}
}

func (s *stubGoogleAuthService) Login(auth.LoginRequest) (string, string, users.User, error) {
	return "", "", users.User{}, nil
}
func (s *stubGoogleAuthService) Refresh(string) (string, string, time.Time, users.User, error) {
	return "", "", time.Time{}, users.User{}, nil
}
func (s *stubGoogleAuthService) Me(uuid.UUID) (auth.MeResponse, error) {
	return auth.MeResponse{}, nil
}
func (s *stubGoogleAuthService) Logout(string) error { return nil }
func (s *stubGoogleAuthService) Register(context.Context, users.UserRequest) (users.User, error) {
	return users.User{}, nil
}
func (s *stubGoogleAuthService) VerifyEmail(string) error                           { return nil }
func (s *stubGoogleAuthService) ResendVerificationEmail(context.Context, string) error { return nil }
func (s *stubGoogleAuthService) ForgotPassword(context.Context, string) error       { return nil }
func (s *stubGoogleAuthService) ResetPassword(auth.ResetPasswordRequest) error {
	return nil
}
func (s *stubGoogleAuthService) GoogleLoginURL(string) (string, error) {
	return s.loginURL, s.loginErr
}
func (s *stubGoogleAuthService) GoogleCallback(context.Context, string, bool) (auth.GoogleCallbackResult, error) {
	return s.callbackRes, s.callbackErr
}
func (s *stubGoogleAuthService) GetGoogleSetupInfo(string) (auth.GoogleSetupInfoResponse, error) {
	return s.setupInfo, s.setupInfoErr
}
func (s *stubGoogleAuthService) CompleteGoogleSetup(_ string, req auth.GoogleCompleteRequest) (string, string, bool, users.User, error) {
	s.completeReq = req
	return s.completeResp.access, s.completeResp.refresh, s.completeResp.remember, users.User{}, s.completeErr
}

func cookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestGoogleOAuthHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevCfg := config.Cfg
	t.Cleanup(func() { config.Cfg = prevCfg })
	config.Cfg = &config.Config{
		AppEnv:              "development",
		FrontendRedirectURL: "http://localhost:3000/auth/callback",
	}

	t.Run("GoogleLogin returns 503 when not configured", func(t *testing.T) {
		svc := &stubGoogleAuthService{loginErr: auth.ErrGoogleOAuthNotConfigured}
		h := NewAuthHandler(svc)
		r := gin.New()
		r.GET("/auth/google/login", h.GoogleLogin)

		req := httptest.NewRequest(http.MethodGet, "/auth/google/login", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503, got %d", rec.Code)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("expected no cookies on 503 error")
		}
	})

	t.Run("GoogleCallback redirects to setup mode for first-time user", func(t *testing.T) {
		svc := &stubGoogleAuthService{
			callbackRes: auth.GoogleCallbackResult{
				NeedsSetup: true,
				SetupToken: "setup-jwt-token",
			},
		}
		h := NewAuthHandler(svc)
		r := gin.New()
		r.GET("/auth/google/callback", h.GoogleCallback)

		req := httptest.NewRequest(http.MethodGet, "/auth/google/callback?state=st1&code=cd1", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "st1"})
		req.AddCookie(&http.Cookie{Name: "oauth_remember", Value: "true"})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusTemporaryRedirect {
			t.Fatalf("expected 307 redirect, got %d", rec.Code)
		}
		loc, err := url.Parse(rec.Header().Get("Location"))
		if err != nil || loc.Path != "/auth/callback" || loc.Query().Get("mode") != "setup" {
			t.Fatalf("unexpected redirect location: %q", rec.Header().Get("Location"))
		}
		setupCookie := cookieByName(rec.Result().Cookies(), "oauth_setup_token")
		if setupCookie == nil || setupCookie.Value != "setup-jwt-token" || !setupCookie.HttpOnly {
			t.Fatalf("expected HttpOnly oauth_setup_token cookie, got %+v", setupCookie)
		}
	})

	t.Run("GoogleCallback logs in directly for existing user", func(t *testing.T) {
		svc := &stubGoogleAuthService{
			callbackRes: auth.GoogleCallbackResult{
				NeedsSetup:   false,
				AccessToken:  "acc-123",
				RefreshToken: "ref-456",
			},
		}
		h := NewAuthHandler(svc)
		r := gin.New()
		r.GET("/auth/google/callback", h.GoogleCallback)

		req := httptest.NewRequest(http.MethodGet, "/auth/google/callback?state=st1&code=cd1", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "st1"})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusTemporaryRedirect {
			t.Fatalf("expected 307 redirect, got %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if loc != "http://localhost:3000/auth/callback" {
			t.Fatalf("unexpected redirect location: %q", loc)
		}
		if acc := cookieByName(rec.Result().Cookies(), "access_token"); acc == nil || acc.Value != "acc-123" {
			t.Fatalf("expected access_token cookie, got %+v", acc)
		}
		if ref := cookieByName(rec.Result().Cookies(), "refresh_token"); ref == nil || ref.Value != "ref-456" {
			t.Fatalf("expected refresh_token cookie, got %+v", ref)
		}
	})

	t.Run("GoogleSetupInfo and GoogleComplete lifecycle", func(t *testing.T) {
		svc := &stubGoogleAuthService{
			setupInfo: auth.GoogleSetupInfoResponse{
				Name:  "Andri Google",
				Email: "andri@gmail.com",
			},
		}
		svc.completeResp.access = "new-acc"
		svc.completeResp.refresh = "new-ref"
		svc.completeResp.remember = true

		h := NewAuthHandler(svc)
		r := gin.New()
		r.GET("/auth/google/setup", h.GoogleSetupInfo)
		r.POST("/auth/google/complete", h.GoogleComplete)

		// Missing setup cookie returns 401
		reqNoCookie := httptest.NewRequest(http.MethodGet, "/auth/google/setup", nil)
		recNoCookie := httptest.NewRecorder()
		r.ServeHTTP(recNoCookie, reqNoCookie)
		if recNoCookie.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without cookie, got %d", recNoCookie.Code)
		}

		// Valid setup cookie returns Google name and email
		reqInfo := httptest.NewRequest(http.MethodGet, "/auth/google/setup", nil)
		reqInfo.AddCookie(&http.Cookie{Name: "oauth_setup_token", Value: "setup-tok"})
		recInfo := httptest.NewRecorder()
		r.ServeHTTP(recInfo, reqInfo)
		if recInfo.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", recInfo.Code)
		}
		var gotInfo auth.GoogleSetupInfoResponse
		if err := json.Unmarshal(recInfo.Body.Bytes(), &gotInfo); err != nil || gotInfo.Name != "Andri Google" {
			t.Fatalf("unexpected info payload: %s err=%v", recInfo.Body.String(), err)
		}

		// Complete setup returns tokens and clears oauth_setup_token
		reqComplete := httptest.NewRequest(http.MethodPost, "/auth/google/complete", bytes.NewBufferString(`{"name":"andri_user","password":"secret123","confirm_password":"secret123"}`))
		reqComplete.Header.Set("Content-Type", "application/json")
		reqComplete.AddCookie(&http.Cookie{Name: "oauth_setup_token", Value: "setup-tok"})
		recComplete := httptest.NewRecorder()
		r.ServeHTTP(recComplete, reqComplete)
		if recComplete.Code != http.StatusOK {
			t.Fatalf("expected 200 on complete, got %d (%s)", recComplete.Code, recComplete.Body.String())
		}
		if svc.completeReq.Name != "andri_user" {
			t.Fatalf("expected Name=andri_user, got %q", svc.completeReq.Name)
		}
		if cleared := cookieByName(recComplete.Result().Cookies(), "oauth_setup_token"); cleared == nil || cleared.MaxAge >= 0 {
			t.Fatalf("expected oauth_setup_token cleared, got %+v", cleared)
		}
		if ref := cookieByName(recComplete.Result().Cookies(), "refresh_token"); ref == nil || ref.Value != "new-ref" || ref.MaxAge != 7*24*3600 {
			t.Fatalf("expected 7-day refresh_token cookie, got %+v", ref)
		}

		// Already registered returns 409
		svc.setupInfoErr = errors.Join(auth.ErrOAuthEmailAlreadyRegistered)
		reqConflict := httptest.NewRequest(http.MethodGet, "/auth/google/setup", nil)
		reqConflict.AddCookie(&http.Cookie{Name: "oauth_setup_token", Value: "setup-tok"})
		recConflict := httptest.NewRecorder()
		r.ServeHTTP(recConflict, reqConflict)
		if recConflict.Code != http.StatusConflict {
			t.Fatalf("expected 409 conflict, got %d", recConflict.Code)
		}
	})
}
