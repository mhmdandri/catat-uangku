package handler

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/dashboard"
	"catatan-keuangan/modules/transactions"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubDashboardService struct {
	gotUserID uuid.UUID
	gotMonths int
	resp      dashboard.DashboardSummaryResponse
	err       error
}

func (s *stubDashboardService) GetSummary(userID uuid.UUID, months int) (dashboard.DashboardSummaryResponse, error) {
	s.gotUserID = userID
	s.gotMonths = months
	return s.resp, s.err
}

func TestDashboardGetSummary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	svc := &stubDashboardService{
		resp: dashboard.DashboardSummaryResponse{
			AccountsSummary:    []accounts.AccountSummaryResponse{},
			Accounts:           []accounts.AccountListItemResponse{},
			CurrentMonth:       dashboard.CurrentMonthSummary{TotalIncome: 1000, TotalExpense: 400, NetCashflow: 600, TransactionCount: 2},
			MonthlyCashflow:    []dashboard.MonthlyCashflowPoint{},
			ExpenseByCategory:  []dashboard.CategoryExpensePoint{},
			RecentTransactions: []transactions.TransactionResponse{},
		},
	}
	h := NewDashboardHandler(svc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.GET("/dashboard/summary", h.GetSummary)

	reqBad := httptest.NewRequest(http.MethodGet, "/dashboard/summary?months=abc", nil)
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid months, got %d", recBad.Code)
	}

	reqOK := httptest.NewRequest(http.MethodGet, "/dashboard/summary?months=3", nil)
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid request, got %d", recOK.Code)
	}
	if svc.gotUserID != userID || svc.gotMonths != 3 {
		t.Fatalf("unexpected service args: userID=%s months=%d", svc.gotUserID, svc.gotMonths)
	}

	var body struct {
		Data dashboard.DashboardSummaryResponse `json:"data"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse response JSON: %v", err)
	}
	if body.Data.CurrentMonth.NetCashflow != 600 {
		t.Fatalf("unexpected net cashflow: %+v", body.Data.CurrentMonth)
	}
}
