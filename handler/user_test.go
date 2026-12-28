package handler

import (
	"bytes"
	"catatan-keuangan/modules/users"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type spyUserService struct {
	gotUpdateID  uuid.UUID
	gotUpdateReq users.UpdateUserRequest
	user         users.User
	changePwdErr error
}

func (s *spyUserService) FindAll() ([]users.User, error)       { return []users.User{s.user}, nil }
func (s *spyUserService) FindByID(uuid.UUID) (users.User, error) { return s.user, nil }
func (s *spyUserService) Create(users.UserRequest) (users.User, error) {
	return s.user, nil
}
func (s *spyUserService) Update(id uuid.UUID, req users.UpdateUserRequest) (users.User, error) {
	s.gotUpdateID = id
	s.gotUpdateReq = req
	s.user.Name = req.Name
	return s.user, nil
}
func (s *spyUserService) Delete(uuid.UUID) (users.User, error) { return s.user, nil }
func (s *spyUserService) ChangePassword(uuid.UUID, users.ChangePasswordRequest) error {
	return s.changePwdErr
}
func (s *spyUserService) RequestEmailChange(context.Context, uuid.UUID, users.RequestEmailChangeRequest) error {
	return nil
}
func (s *spyUserService) ConfirmEmailChange(string) error { return nil }

func TestUpdateUserHandlerAllowlistAndAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	uid := uuid.New()
	svc := &spyUserService{
		user: users.User{
			ID:       uid,
			Name:     "Original",
			Email:    "original@example.com",
			Password: "$2a$10$secretpasswordhash",
		},
	}
	h := NewUserHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", uid.String())
		c.Next()
	})
	r.PUT("/users/:id", h.UpdateUserHandler)
	r.PUT("/users/password", h.ChangePassword)

	// Attempting to update another user's ID must return 403
	body := `{"name":"Attacker","email":"hacked@example.com","password":"newpassword123"}`
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/users/"+uuid.NewString(), bytes.NewBufferString(body)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user update, got %d", rec.Code)
	}

	// Self update with extra email/password fields must only update name and preserve email/password
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/users/"+uid.String(), bytes.NewBufferString(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for self update, got %d body=%s", rec.Code, rec.Body.String())
	}
	if svc.user.Email != "original@example.com" {
		t.Fatalf("email must remain unchanged, got %q", svc.user.Email)
	}
	if strings.Contains(rec.Body.String(), "secretpasswordhash") || strings.Contains(rec.Body.String(), `"password"`) {
		t.Fatalf("response must never expose password hash: %s", rec.Body.String())
	}

	// ChangePassword clears auth cookies and signals reauth_required
	pwdBody, _ := json.Marshal(map[string]string{
		"old_password":     "oldpass123",
		"new_password":     "newpass123",
		"confirm_password": "newpass123",
	})
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/users/password", bytes.NewReader(pwdBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for ChangePassword, got %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Header().Values("Set-Cookie")
	if len(cookies) < 2 {
		t.Fatalf("expected auth cookies cleared on ChangePassword, got %v", cookies)
	}
}
