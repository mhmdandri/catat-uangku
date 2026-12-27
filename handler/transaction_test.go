package handler

import (
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestParseDateRangeUsesAsiaJakartaAcrossLocalTZ(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLocal := time.Local
	t.Cleanup(func() { time.Local = prevLocal })

	// 2026-03-31 18:00 UTC == 2026-04-01 01:00 WIB
	edgeNow := time.Date(2026, time.March, 31, 18, 0, 0, 0, time.UTC)

	for _, loc := range []*time.Location{time.UTC, common.JakartaLocation()} {
		time.Local = loc

		// 1. Default current-month boundary when start_date & end_date are empty
		cDefault, _ := gin.CreateTestContext(httptest.NewRecorder())
		cDefault.Request = httptest.NewRequest(http.MethodGet, "/transactions", nil)
		start, end, err := parseDateRangeAt(cDefault, edgeNow)
		if err != nil {
			t.Fatalf("parseDateRangeAt default failed in %s: %v", loc, err)
		}
		wantStart := time.Date(2026, time.March, 31, 17, 0, 0, 0, time.UTC) // 2026-04-01 00:00 WIB
		wantEnd := time.Date(2026, time.April, 30, 17, 0, 0, 0, time.UTC)   // 2026-05-01 00:00 WIB
		if !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("loc=%s default range=[%s,%s), want [%s,%s)", loc, start, end, wantStart, wantEnd)
		}

		// 2. Explicit YYYY-MM-DD filter parsed in Asia/Jakarta
		cFilter, _ := gin.CreateTestContext(httptest.NewRecorder())
		cFilter.Request = httptest.NewRequest(http.MethodGet, "/transactions?start_date=2026-04-01&end_date=2026-04-30", nil)
		fStart, fEnd, err := parseDateRangeAt(cFilter, edgeNow)
		if err != nil {
			t.Fatalf("parseDateRangeAt explicit failed in %s: %v", loc, err)
		}
		if !fStart.Equal(wantStart) || !fEnd.Equal(wantEnd) {
			t.Fatalf("loc=%s explicit range=[%s,%s), want [%s,%s)", loc, fStart, fEnd, wantStart, wantEnd)
		}
		if fStart.Location().String() != common.JakartaLocation().String() {
			t.Fatalf("expected Asia/Jakarta location, got %s", fStart.Location())
		}
	}
}

func TestGetTransactionsByGroupIDPagination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	groupID := uuid.New()

	svc := &stubTxService{
		paginatedRes: transactions.PaginatedGroupTransactionsResult{
			Transactions: []transactions.Transactions{
				{ID: uuid.New(), Title: "Belanja", Type: "expense", TotalAmount: 50000, Scope: "group", Date: time.Now()},
			},
			Summary: transactions.TransactionSummary{TotalCount: 12, TotalIncome: 200000, TotalExpense: 150000},
			Pagination: transactions.TransactionPagination{
				Page:       2,
				Limit:      5,
				TotalItems: 7,
				TotalPages: 2,
			},
		},
	}
	h := NewTransactionHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.GET("/transactions/group/:id", h.GetTransactionsByGroupID)

	req := httptest.NewRequest(http.MethodGet, "/transactions/group/"+groupID.String()+"?page=2&limit=5&type=expense", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if svc.gotGroupID != groupID || svc.gotGroupPage != 2 || svc.gotGroupLimit != 5 || svc.gotGroupType != "expense" {
		t.Fatalf("unexpected forwarded params: group=%s page=%d limit=%d type=%q", svc.gotGroupID, svc.gotGroupPage, svc.gotGroupLimit, svc.gotGroupType)
	}

	var body struct {
		Summary    transactions.TransactionSummary    `json:"summary"`
		Pagination transactions.TransactionPagination `json:"pagination"`
		Data       []transactions.TransactionResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Pagination.Page != 2 || body.Pagination.Limit != 5 || body.Pagination.TotalItems != 7 || body.Pagination.TotalPages != 2 {
		t.Fatalf("unexpected pagination payload: %+v", body.Pagination)
	}
	if body.Summary.TotalCount != 12 || len(body.Data) != 1 {
		t.Fatalf("unexpected summary/data: summary=%+v dataLen=%d", body.Summary, len(body.Data))
	}

	// Invalid query params must return 400
	for _, badQuery := range []string{"?page=0", "?limit=-1", "?type=transfer"} {
		badReq := httptest.NewRequest(http.MethodGet, "/transactions/group/"+groupID.String()+badQuery, nil)
		badRec := httptest.NewRecorder()
		r.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", badQuery, badRec.Code)
		}
	}
}

func TestGetTransactionByUserIDPagination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()

	svc := &stubTxService{
		paginatedRes: transactions.PaginatedGroupTransactionsResult{
			Transactions: []transactions.Transactions{
				{ID: uuid.New(), Title: "Kopi", Type: "expense", TotalAmount: 25000, Scope: "personal", Date: time.Now()},
			},
			Summary: transactions.TransactionSummary{TotalCount: 9, TotalIncome: 500000, TotalExpense: 125000},
			Pagination: transactions.TransactionPagination{
				Page:       1,
				Limit:      5,
				TotalItems: 2,
				TotalPages: 1,
			},
		},
	}
	h := NewTransactionHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.GET("/transactions/user/:id", h.GetTransactionByUserID)

	req := httptest.NewRequest(http.MethodGet, "/transactions/user/"+userID.String()+"?page=1&limit=5&type=expense&scope=group&q=kopi", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if svc.gotUserID != userID || svc.gotUserPage != 1 || svc.gotUserLimit != 5 || svc.gotUserType != "expense" || svc.gotUserScope != "group" || svc.gotUserSearch != "kopi" {
		t.Fatalf("unexpected forwarded user params: user=%s page=%d limit=%d type=%q scope=%q q=%q", svc.gotUserID, svc.gotUserPage, svc.gotUserLimit, svc.gotUserType, svc.gotUserScope, svc.gotUserSearch)
	}

	// scope=all normalizes to empty string
	allReq := httptest.NewRequest(http.MethodGet, "/transactions/user/"+userID.String()+"?page=1&limit=5&scope=all", nil)
	allRec := httptest.NewRecorder()
	r.ServeHTTP(allRec, allReq)
	if allRec.Code != http.StatusOK || svc.gotUserScope != "" {
		t.Fatalf("expected 200 with empty normalized scope, got status=%d scope=%q", allRec.Code, svc.gotUserScope)
	}

	// Invalid scope must return 400
	badScopeReq := httptest.NewRequest(http.MethodGet, "/transactions/user/"+userID.String()+"?scope=company", nil)
	badScopeRec := httptest.NewRecorder()
	r.ServeHTTP(badScopeRec, badScopeReq)
	if badScopeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d", badScopeRec.Code)
	}

	// Cross-user access must still return 403
	otherReq := httptest.NewRequest(http.MethodGet, "/transactions/user/"+uuid.New().String()+"?page=1&limit=5", nil)
	otherRec := httptest.NewRecorder()
	r.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user query, got %d", otherRec.Code)
	}
}

func TestParseDateRangeForPeriodSupportsCustomStartDayAndOffset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	loc := common.JakartaLocation()
	now := time.Date(2026, time.December, 27, 10, 0, 0, 0, loc)

	cCur, _ := gin.CreateTestContext(httptest.NewRecorder())
	cCur.Request = httptest.NewRequest(http.MethodGet, "/transactions", nil)
	start, end, info, err := parseDateRangeForPeriod(cCur, now, 26)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if start.Format("2006-01-02") != "2026-12-26" || end.Format("2006-01-02") != "2027-01-26" || info.EndDate != "2027-01-25" || info.StartDay != 26 {
		t.Fatalf("unexpected current custom period: start=%s end=%s info=%+v", start, end, info)
	}

	cPrev, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPrev.Request = httptest.NewRequest(http.MethodGet, "/transactions?period_offset=-1", nil)
	pStart, pEnd, pInfo, err := parseDateRangeForPeriod(cPrev, now, 26)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pStart.Format("2006-01-02") != "2026-11-26" || pEnd.Format("2006-01-02") != "2026-12-26" || pInfo.Label != "26 Nov 2026 - 25 Des 2026" {
		t.Fatalf("unexpected shifted custom period: start=%s end=%s info=%+v", pStart, pEnd, pInfo)
	}

	cBad, _ := gin.CreateTestContext(httptest.NewRecorder())
	cBad.Request = httptest.NewRequest(http.MethodGet, "/transactions?period_offset=abc", nil)
	if _, _, _, err := parseDateRangeForPeriod(cBad, now, 26); err == nil {
		t.Fatalf("expected error for invalid period_offset")
	}
}
