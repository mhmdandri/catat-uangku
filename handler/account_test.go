package handler

import (
	"bytes"
	"catatan-keuangan/modules/accounts"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubAccountService struct {
	createResp accounts.Account
	createErr  error
	updateResp accounts.Account
	updateErr  error
}

func (s *stubAccountService) Create(uuid.UUID, accounts.AccountRequest) (accounts.Account, error) {
	return s.createResp, s.createErr
}

func (s *stubAccountService) FindByID(uuid.UUID, uuid.UUID) (accounts.Account, error) {
	return accounts.Account{}, nil
}

func (s *stubAccountService) Update(uuid.UUID, uuid.UUID, accounts.AccountUpdateRequest) (accounts.Account, error) {
	return s.updateResp, s.updateErr
}

func (s *stubAccountService) Delete(uuid.UUID, uuid.UUID) (accounts.Account, error) {
	return accounts.Account{}, nil
}

func (s *stubAccountService) FindByUserID(uuid.UUID) ([]accounts.Account, error) {
	return nil, nil
}

func TestCreateAccountHandlerErrorMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	validBody := `{"name":"GoPay","type":"e-wallet","number":"08123456789","first_balance":0,"currency":"IDR","scope":"personal","is_active":true}`

	tests := []struct {
		name           string
		serviceErr     error
		wantStatus     int
		wantErrContain string
		forbidContain  string
	}{
		{
			name:           "duplicate number maps to 409",
			serviceErr:     accounts.ErrDuplicateAccountNumber,
			wantStatus:     http.StatusConflict,
			wantErrContain: "Nomor rekening sudah terdaftar",
			forbidContain:  "SQLSTATE",
		},
		{
			name:           "validation error maps to 400",
			serviceErr:     accounts.ErrInvalidAccountType,
			wantStatus:     http.StatusBadRequest,
			wantErrContain: accounts.ErrInvalidAccountType.Error(),
		},
		{
			name:           "unexpected db error maps to 500 without leaking raw sql",
			serviceErr:     errors.New(`ERROR: duplicate key value violates unique constraint "idx_accounts_number" (SQLSTATE 23505)`),
			wantStatus:     http.StatusInternalServerError,
			wantErrContain: "Gagal membuat rekening",
			forbidContain:  "SQLSTATE",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewAccountHandler(&stubAccountService{createErr: tc.serviceErr})
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set("userID", userID.String())
				c.Next()
			})
			r.POST("/accounts", h.CreateAccountHandler)

			req := httptest.NewRequest(http.MethodPost, "/accounts", bytes.NewBufferString(validBody))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d (body: %s)", tc.wantStatus, rec.Code, rec.Body.String())
			}

			var payload map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("failed to decode json: %v", err)
			}
			if !strings.Contains(payload["error"], tc.wantErrContain) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErrContain, payload["error"])
			}
			if tc.forbidContain != "" && strings.Contains(payload["error"], tc.forbidContain) {
				t.Fatalf("error must not leak %q, got %q", tc.forbidContain, payload["error"])
			}
		})
	}
}

func TestUpdateAccountHandlerConflictMapping(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	accountID := uuid.New()

	h := NewAccountHandler(&stubAccountService{updateErr: accounts.ErrDuplicateAccountNumber})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.PUT("/accounts/:id", h.UpdateAccountHandler)

	body := `{"name":"GoPay","type":"e-wallet","number":"08123456789","currency":"IDR","is_active":true}`
	req := httptest.NewRequest(http.MethodPut, "/accounts/"+accountID.String(), bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected status 409, got %d (body: %s)", rec.Code, rec.Body.String())
	}
}
