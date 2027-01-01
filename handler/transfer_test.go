package handler

import (
	"bytes"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type stubTxService struct {
	gotUserID      uuid.UUID
	gotTxID        uuid.UUID
	gotReq         transactions.TransferRequest
	gotGroupID     uuid.UUID
	gotGroupType   string
	gotGroupSearch string
	gotGroupPage   int
	gotGroupLimit  int
	gotUserSearch  string
	gotUserScope   string
	gotUserType    string
	gotUserPage    int
	gotUserLimit   int
	res            transactions.TransferResult
	paginatedRes   transactions.PaginatedGroupTransactionsResult
	err            error
}

func (s *stubTxService) Create(uuid.UUID, transactions.TransactionRequest) (transactions.Transactions, error) {
	return transactions.Transactions{}, nil
}
func (s *stubTxService) CreateTransfer(userID uuid.UUID, req transactions.TransferRequest) (transactions.TransferResult, error) {
	s.gotUserID = userID
	s.gotReq = req
	return s.res, s.err
}
func (s *stubTxService) GetTransferByTransactionID(userID, id uuid.UUID) (transactions.TransferResult, error) {
	s.gotUserID = userID
	s.gotTxID = id
	return s.res, s.err
}
func (s *stubTxService) UpdateTransfer(userID, id uuid.UUID, req transactions.TransferRequest) (transactions.TransferResult, error) {
	s.gotUserID = userID
	s.gotTxID = id
	s.gotReq = req
	return s.res, s.err
}
func (s *stubTxService) FindByID(uuid.UUID, uuid.UUID) (transactions.Transactions, error) {
	return transactions.Transactions{}, nil
}
func (s *stubTxService) FindAll(uuid.UUID, time.Time, time.Time) ([]transactions.Transactions, error) {
	return nil, nil
}
func (s *stubTxService) Delete(uuid.UUID, uuid.UUID) error { return nil }
func (s *stubTxService) Update(uuid.UUID, uuid.UUID, transactions.TransactionRequest) (transactions.Transactions, error) {
	return transactions.Transactions{}, nil
}
func (s *stubTxService) GetTransactionByAccountID(uuid.UUID, uuid.UUID, time.Time, time.Time) ([]transactions.Transactions, error) {
	return nil, nil
}
func (s *stubTxService) GetTransactionByUserID(uuid.UUID, time.Time, time.Time) ([]transactions.Transactions, error) {
	return nil, nil
}
func (s *stubTxService) GetTransactionByUserIDPaginated(userID uuid.UUID, _ time.Time, _ time.Time, txType, scope, search string, page, limit int) (transactions.PaginatedGroupTransactionsResult, error) {
	s.gotUserID = userID
	s.gotUserType = txType
	s.gotUserScope = scope
	s.gotUserSearch = search
	s.gotUserPage = page
	s.gotUserLimit = limit
	return s.paginatedRes, s.err
}
func (s *stubTxService) GetTransactionByGroupID(uuid.UUID, uuid.UUID, time.Time, time.Time) ([]transactions.Transactions, error) {
	return nil, nil
}
func (s *stubTxService) GetTransactionByGroupIDPaginated(userID, groupID uuid.UUID, _ time.Time, _ time.Time, txType, search string, page, limit int) (transactions.PaginatedGroupTransactionsResult, error) {
	s.gotUserID = userID
	s.gotGroupID = groupID
	s.gotGroupType = txType
	s.gotGroupSearch = search
	s.gotGroupPage = page
	s.gotGroupLimit = limit
	return s.paginatedRes, s.err
}
func (s *stubTxService) AuthorizeAttachmentRead(uuid.UUID, uuid.UUID) error  { return nil }
func (s *stubTxService) AuthorizeAttachmentWrite(uuid.UUID, uuid.UUID) error { return nil }

func TestCreateTransferHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	fromID := uuid.New()
	toID := uuid.New()
	catID := uuid.New()

	svc := &stubTxService{
		res: transactions.TransferResult{
			ExpenseTransaction: transactions.Transactions{ID: uuid.New(), Title: "Tarikan (Transfer Out)", Type: "expense", TotalAmount: 500000, Scope: "personal"},
			IncomeTransaction:  transactions.Transactions{ID: uuid.New(), Title: "Tarikan (Transfer In)", Type: "income", TotalAmount: 500000, Scope: "personal"},
		},
	}
	h := NewTransactionHandler(svc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-No-Auth") == "" {
			c.Set("userID", userID.String())
		}
		c.Next()
	})
	r.POST("/transactions/transfer", h.CreateTransfer)

	validPayload, _ := json.Marshal(map[string]any{
		"from_account_id": fromID.String(),
		"to_account_id":   toID.String(),
		"category_id":     catID.String(),
		"title":           "Tarikan",
		"total_amount":    500000,
	})

	// 1. Success -> 201
	reqOK := httptest.NewRequest(http.MethodPost, "/transactions/transfer", bytes.NewReader(validPayload))
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d body=%s", recOK.Code, recOK.Body.String())
	}
	var resp struct {
		Expense transactions.Transactions `json:"expense_transaction"`
		Income  transactions.Transactions `json:"income_transaction"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if resp.Expense.Type != "expense" || resp.Income.Type != "income" || svc.gotUserID != userID {
		t.Fatalf("unexpected response/args: %+v userID=%s", resp, svc.gotUserID)
	}

	// 1b. Success without category_id -> 201 (defaults to DB Transfer category)
	noCatPayload, _ := json.Marshal(map[string]any{
		"from_account_id": fromID.String(),
		"to_account_id":   toID.String(),
		"title":           "Tarikan Otomatis",
		"total_amount":    250000,
	})
	reqNoCat := httptest.NewRequest(http.MethodPost, "/transactions/transfer", bytes.NewReader(noCatPayload))
	reqNoCat.Header.Set("Content-Type", "application/json")
	recNoCat := httptest.NewRecorder()
	r.ServeHTTP(recNoCat, reqNoCat)
	if recNoCat.Code != http.StatusCreated {
		t.Fatalf("expected 201 without category_id, got %d body=%s", recNoCat.Code, recNoCat.Body.String())
	}
	if svc.gotReq.CategoryID != nil {
		t.Fatalf("expected nil CategoryID when omitted, got %v", svc.gotReq.CategoryID)
	}

	// 2. Missing auth -> 401
	reqNoAuth := httptest.NewRequest(http.MethodPost, "/transactions/transfer", bytes.NewReader(validPayload))
	reqNoAuth.Header.Set("Content-Type", "application/json")
	reqNoAuth.Header.Set("X-No-Auth", "1")
	recNoAuth := httptest.NewRecorder()
	r.ServeHTTP(recNoAuth, reqNoAuth)
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without userID, got %d", recNoAuth.Code)
	}

	// 3. Invalid amount (<= 0) -> 400
	badAmount, _ := json.Marshal(map[string]any{
		"from_account_id": fromID.String(),
		"to_account_id":   toID.String(),
		"category_id":     catID.String(),
		"title":           "Tarikan",
		"total_amount":    0,
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/transactions/transfer", bytes.NewReader(badAmount))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for amount<=0, got %d", recBad.Code)
	}

	// 4. Service errors (forbidden / not found / validation) -> 400
	for _, svcErr := range []error{common.ErrForbidden, gorm.ErrRecordNotFound, errors.New("akun asal tidak aktif")} {
		svc.err = svcErr
		reqErr := httptest.NewRequest(http.MethodPost, "/transactions/transfer", bytes.NewReader(validPayload))
		reqErr.Header.Set("Content-Type", "application/json")
		recErr := httptest.NewRecorder()
		r.ServeHTTP(recErr, reqErr)
		if recErr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %v, got %d", svcErr, recErr.Code)
		}
	}
}

func TestGetAndUpdateTransferHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	txID := uuid.New()
	fromID := uuid.New()
	toID := uuid.New()
	transferID := uuid.New()

	svc := &stubTxService{
		res: transactions.TransferResult{
			ExpenseTransaction: transactions.Transactions{
				ID: txID, Title: "Reimburse (Transfer Out)", Type: "expense",
				TotalAmount: 300000, Scope: "group", IsTransfer: true, TransferID: &transferID, Date: time.Now(),
			},
			IncomeTransaction: transactions.Transactions{
				ID: uuid.New(), Title: "Reimburse (Transfer In)", Type: "income",
				TotalAmount: 300000, Scope: "personal", IsTransfer: true, TransferID: &transferID, Date: time.Now(),
			},
		},
	}
	h := NewTransactionHandler(svc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	// Mount both transfer routes and :id routes to ensure no Gin route conflicts
	r.POST("/transactions/transfer", h.CreateTransfer)
	r.GET("/transactions/transfer/:id", h.GetTransfer)
	r.PUT("/transactions/transfer/:id", h.UpdateTransfer)
	r.GET("/transactions/:id", h.GetTransactionByID)
	r.PUT("/transactions/:id", h.UpdateTransaction)

	// 1. GET transfer -> 200
	getReq := httptest.NewRequest(http.MethodGet, "/transactions/transfer/"+txID.String(), nil)
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET transfer, got %d body=%s", getRec.Code, getRec.Body.String())
	}
	if svc.gotTxID != txID || svc.gotUserID != userID {
		t.Fatalf("unexpected forwarded args: txID=%s userID=%s", svc.gotTxID, svc.gotUserID)
	}

	// 2. PUT transfer -> 200
	payload, _ := json.Marshal(map[string]any{
		"from_account_id": fromID.String(),
		"to_account_id":   toID.String(),
		"title":           "Reimburse",
		"total_amount":    300000,
	})
	putReq := httptest.NewRequest(http.MethodPut, "/transactions/transfer/"+txID.String(), bytes.NewReader(payload))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	r.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on PUT transfer, got %d body=%s", putRec.Code, putRec.Body.String())
	}
	if svc.gotReq.FromAccountID != fromID || svc.gotReq.ToAccountID != toID || svc.gotReq.TotalAmount != 300000 {
		t.Fatalf("unexpected forwarded PUT payload: %+v", svc.gotReq)
	}

	// 3. Forbidden -> 403, NotFound -> 404
	svc.err = common.ErrForbidden
	forbRec := httptest.NewRecorder()
	r.ServeHTTP(forbRec, httptest.NewRequest(http.MethodGet, "/transactions/transfer/"+txID.String(), nil))
	if forbRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", forbRec.Code)
	}

	svc.err = gorm.ErrRecordNotFound
	nfRec := httptest.NewRecorder()
	r.ServeHTTP(nfRec, httptest.NewRequest(http.MethodGet, "/transactions/transfer/"+txID.String(), nil))
	if nfRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", nfRec.Code)
	}
}
