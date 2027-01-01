package handler

import (
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func bindTransactionRequest(c *gin.Context, dst *transactions.TransactionRequest) (int, error) {
	ct := strings.ToLower(strings.TrimSpace(c.ContentType()))
	switch ct {
	case "", binding.MIMEJSON:
		if err := c.ShouldBindJSON(dst); err != nil {
			return http.StatusBadRequest, err
		}
		return http.StatusOK, nil
	case binding.MIMEMultipartPOSTForm:
		if err := c.ShouldBindWith(dst, binding.FormMultipart); err != nil {
			return http.StatusBadRequest, err
		}
		return http.StatusOK, nil
	case binding.MIMEPOSTForm:
		if err := c.ShouldBindWith(dst, binding.Form); err != nil {
			return http.StatusBadRequest, err
		}
		return http.StatusOK, nil
	default:
		return http.StatusUnsupportedMediaType, errors.New("Content-Type tidak didukung")
	}
}

type transactionHandler struct {
	transactionService transactions.Service
	userPeriodLookup   func(userID uuid.UUID) int
	groupPeriodLookup  func(groupID uuid.UUID) int
}

func NewTransactionHandler(transactionService transactions.Service) *transactionHandler {
	return &transactionHandler{transactionService: transactionService}
}

func (h *transactionHandler) WithPeriodLookups(
	userLookup func(userID uuid.UUID) int,
	groupLookup func(groupID uuid.UUID) int,
) *transactionHandler {
	h.userPeriodLookup = userLookup
	h.groupPeriodLookup = groupLookup
	return h
}

func (h *transactionHandler) resolveUserStartDay(userID uuid.UUID) int {
	if h.userPeriodLookup == nil {
		return 1
	}
	return common.NormalizePeriodStartDay(h.userPeriodLookup(userID))
}

func (h *transactionHandler) resolveGroupStartDay(groupID uuid.UUID) int {
	if h.groupPeriodLookup == nil {
		return 1
	}
	return common.NormalizePeriodStartDay(h.groupPeriodLookup(groupID))
}

// CreateTransaction godoc
// @Summary Buat transaksi
// @Tags Transactions
// @Security BearerAuth
// @Accept multipart/form-data
// @Produce json
// @Param group_id formData string false "Group ID (isi saat scope=group)"
// @Param category_id formData string true "Category ID"
// @Param account_id formData string true "Account ID"
// @Param type formData string true "income atau expense"
// @Param total_amount formData number true "Nominal transaksi"
// @Param scope formData string true "personal atau group"
// @Param description formData string false "Catatan"
// @Param attachments formData file false "Lampiran transaksi (boleh multiple)"
// @Success 201 {object} TransactionDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /transactions [post]
func (h *transactionHandler) CreateTransaction(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var transactionRequest transactions.TransactionRequest
	if status, err := bindTransactionRequest(c, &transactionRequest); err != nil {
		c.JSON(status, gin.H{
			"error": err.Error(),
		})
		return
	}
	newTransaction, err := h.transactionService.Create(userID, transactionRequest)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"data": transactions.FormatTransactionResponse(newTransaction),
	})
}

// CreateTransfer godoc
// @Summary Transfer dana antar rekening
// @Tags Transactions
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body transactions.TransferRequest true "Data transfer"
// @Success 201 {object} map[string]interface{}
// @Failure 400 {object} ErrorResponse
// @Router /transactions/transfer [post]
func (h *transactionHandler) CreateTransfer(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var req transactions.TransferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	result, err := h.transactionService.CreateTransfer(userID, req)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "akun atau kategori tidak ditemukan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"expense_transaction": result.ExpenseTransaction,
		"income_transaction":  result.IncomeTransaction,
	})
}

// GetTransfer godoc
// @Summary Detail pasangan transaksi transfer
// @Tags Transactions
// @Security BearerAuth
// @Produce json
// @Param id path string true "Transaction ID (salah satu sisi transfer)"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /transactions/transfer/{id} [get]
func (h *transactionHandler) GetTransfer(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	result, err := h.transactionService.GetTransferByTransactionID(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Pasangan transaksi transfer tidak ditemukan"})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"expense_transaction": transactions.FormatTransactionResponse(result.ExpenseTransaction),
		"income_transaction":  transactions.FormatTransactionResponse(result.IncomeTransaction),
	})
}

// UpdateTransfer godoc
// @Summary Perbarui pasangan transaksi transfer (Transfer Out dan Transfer In sekaligus)
// @Tags Transactions
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path string true "Transaction ID (salah satu sisi transfer)"
// @Param request body transactions.TransferRequest true "Data transfer terbaru"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /transactions/transfer/{id} [put]
func (h *transactionHandler) UpdateTransfer(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	var req transactions.TransferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	result, err := h.transactionService.UpdateTransfer(userID, id, req)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Pasangan transaksi transfer tidak ditemukan"})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"expense_transaction": transactions.FormatTransactionResponse(result.ExpenseTransaction),
		"income_transaction":  transactions.FormatTransactionResponse(result.IncomeTransaction),
	})
}

// GetAllTransactions godoc
// @Summary Daftar transaksi
// @Tags Transactions
// @Security BearerAuth
// @Produce json
// @Success 200 {object} TransactionListSummaryResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /transactions [get]
func (h *transactionHandler) GetAllTransactions(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	startDate, endDate, periodInfo, err := parseDateRangeForPeriod(c, time.Now(), h.resolveUserStartDay(userID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	transactionList, err := h.transactionService.FindAll(userID, startDate, endDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	tResponse := transactions.FormatTransactionResponses(transactionList)
	c.JSON(http.StatusOK, gin.H{
		"period": periodInfo,
		"data":   tResponse,
	})
}

// GetTransactionByID godoc
// @Summary Detail transaksi
// @Tags Transactions
// @Security BearerAuth
// @Produce json
// @Param id path string true "Transaction ID"
// @Success 200 {object} TransactionResponseBody
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /transactions/{id} [get]
func (h *transactionHandler) GetTransactionByID(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	transactionData, err := h.transactionService.FindByID(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Transaction tidak ditemukan"})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil data transaction",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": transactions.FormatTransactionResponse(transactionData),
	})
}

// GetTransactionsByAccountID godoc
// @Summary Transaksi berdasarkan akun
// @Tags Transactions
// @Security BearerAuth
// @Produce json
// @Param account_id path string true "Account ID"
// @Success 200 {object} TransactionListResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /transactions/account/{account_id} [get]
func (h *transactionHandler) GetTransactionsByAccountID(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	startDate, endDate, periodInfo, err := parseDateRangeForPeriod(c, time.Now(), h.resolveUserStartDay(userID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	accountID, err := uuid.Parse(c.Param("account_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "account_id tidak valid"})
		return
	}
	transactionsData, err := h.transactionService.GetTransactionByAccountID(userID, accountID, startDate, endDate)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, transactions.ErrTransactionsNotFound) {
			c.JSON(http.StatusOK, gin.H{"period": periodInfo, "data": []transactions.TransactionResponse{}})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil data transactions",
		})
		return
	}
	tResponse := transactions.FormatTransactionResponses(transactionsData)
	c.JSON(http.StatusOK, gin.H{
		"period":  periodInfo,
		"summary": transactions.BuildTransactionSummary(transactionsData),
		"data":    tResponse,
	})
}

type transactionListQuery struct {
	txType      string
	scope       string
	search      string
	page        int
	limit       int
	isPaginated bool
}

func parseTransactionListQuery(c *gin.Context, allowUserFilters bool) (transactionListQuery, bool) {
	pageParam := strings.TrimSpace(c.Query("page"))
	limitParam := strings.TrimSpace(c.Query("limit"))
	typeParam := strings.TrimSpace(strings.ToLower(c.Query("type")))
	scopeParam := ""
	searchParam := strings.TrimSpace(c.Query("q"))
	if allowUserFilters {
		scopeParam = strings.TrimSpace(strings.ToLower(c.Query("scope")))
	}

	if typeParam != "" && typeParam != "all" && typeParam != "income" && typeParam != "expense" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "type tidak valid, gunakan all, income, atau expense"})
		return transactionListQuery{}, false
	}
	if typeParam == "all" {
		typeParam = ""
	}

	if scopeParam != "" && scopeParam != "all" && scopeParam != "personal" && scopeParam != "group" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scope tidak valid, gunakan all, personal, atau group"})
		return transactionListQuery{}, false
	}
	if scopeParam == "all" {
		scopeParam = ""
	}

	isPaginated := pageParam != "" || limitParam != "" || typeParam != "" || scopeParam != "" || searchParam != ""
	page := 1
	limit := 5
	if isPaginated {
		if pageParam != "" {
			parsedPage, convErr := strconv.Atoi(pageParam)
			if convErr != nil || parsedPage < 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "page harus berupa angka >= 1"})
				return transactionListQuery{}, false
			}
			page = parsedPage
		}
		if limitParam != "" {
			parsedLimit, convErr := strconv.Atoi(limitParam)
			if convErr != nil || parsedLimit < 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "limit harus berupa angka >= 1"})
				return transactionListQuery{}, false
			}
			limit = parsedLimit
		}
	}

	return transactionListQuery{
		txType:      typeParam,
		scope:       scopeParam,
		search:      searchParam,
		page:        page,
		limit:       limit,
		isPaginated: isPaginated,
	}, true
}

func writePaginatedTransactionsResponse(c *gin.Context, res transactions.PaginatedGroupTransactionsResult, period common.PeriodInfo) {
	c.JSON(http.StatusOK, gin.H{
		"period":     period,
		"summary":    res.Summary,
		"pagination": res.Pagination,
		"data":       transactions.FormatTransactionResponses(res.Transactions),
	})
}

func (h *transactionHandler) GetTransactionsByGroupID(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
		return
	}
	startDate, endDate, periodInfo, err := parseDateRangeForPeriod(c, time.Now(), h.resolveGroupStartDay(groupID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	listQuery, valid := parseTransactionListQuery(c, false)
	if !valid {
		return
	}
	if listQuery.isPaginated {
		res, err := h.transactionService.GetTransactionByGroupIDPaginated(userID, groupID, startDate, endDate, listQuery.txType, listQuery.search, listQuery.page, listQuery.limit)
		if err != nil {
			if errors.Is(err, common.ErrForbidden) {
				c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Gagal mengambil data transactions",
			})
			return
		}
		writePaginatedTransactionsResponse(c, res, periodInfo)
		return
	}

	transactionsData, err := h.transactionService.GetTransactionByGroupID(userID, groupID, startDate, endDate)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, transactions.ErrTransactionsNotFound) {
			c.JSON(http.StatusOK, gin.H{"period": periodInfo, "data": []transactions.TransactionResponse{}})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil data transactions",
		})
		return
	}
	tResponse := transactions.FormatTransactionResponses(transactionsData)
	c.JSON(http.StatusOK, gin.H{
		"period":  periodInfo,
		"summary": transactions.BuildTransactionSummary(transactionsData),
		"data":    tResponse,
	})
}

// GetTransactionByUserID godoc
// @Summary Transaksi berdasarkan user
// @Tags Transactions
// @Security BearerAuth
// @Produce json
// @Param id path string true "User ID"
// @Success 200 {object} TransactionListResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /transactions/user/{id} [get]
func (h *transactionHandler) GetTransactionByUserID(c *gin.Context) {
	requesterID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_id tidak valid"})
		return
	}
	if targetID != requesterID {
		c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
		return
	}
	startDate, endDate, periodInfo, err := parseDateRangeForPeriod(c, time.Now(), h.resolveUserStartDay(requesterID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	listQuery, valid := parseTransactionListQuery(c, true)
	if !valid {
		return
	}
	if listQuery.isPaginated {
		res, err := h.transactionService.GetTransactionByUserIDPaginated(requesterID, startDate, endDate, listQuery.txType, listQuery.scope, listQuery.search, listQuery.page, listQuery.limit)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Gagal mengambil data transactions",
			})
			return
		}
		writePaginatedTransactionsResponse(c, res, periodInfo)
		return
	}

	transactionsData, err := h.transactionService.GetTransactionByUserID(requesterID, startDate, endDate)
	if err != nil {
		if errors.Is(err, transactions.ErrTransactionsNotFound) {
			c.JSON(http.StatusOK, gin.H{
				"period":  periodInfo,
				"summary": transactions.TransactionSummary{},
				"data":    []transactions.TransactionResponse{},
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil data transactions",
		})
		return
	}
	tResponse := transactions.FormatTransactionResponses(transactionsData)
	c.JSON(http.StatusOK, gin.H{
		"period":  periodInfo,
		"summary": transactions.BuildTransactionSummary(transactionsData),
		"data":    tResponse,
	})
}

func (h *transactionHandler) DeleteTransaction(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	err = h.transactionService.Delete(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Transaction tidak ditemukan"})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal menghapus data transaction",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Transaction berhasil dihapus",
	})
}

// UpdateTransaction godoc
// @Summary Perbarui transaksi
// @Tags Transactions
// @Security BearerAuth
// @Accept multipart/form-data
// @Produce json
// @Param id path string true "Transaction ID"
// @Param group_id formData string false "Group ID (isi saat scope=group)"
// @Param category_id formData string true "Category ID"
// @Param account_id formData string true "Account ID"
// @Param type formData string true "income atau expense"
// @Param total_amount formData number true "Nominal transaksi"
// @Param scope formData string true "personal atau group"
// @Param description formData string false "Catatan"
// @Param attachments formData file false "Lampiran transaksi (boleh multiple)"
// @Success 200 {object} TransactionDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /transactions/{id} [put]
func (h *transactionHandler) UpdateTransaction(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	var transactionRequest transactions.TransactionRequest
	if status, err := bindTransactionRequest(c, &transactionRequest); err != nil {
		c.JSON(status, gin.H{
			"error": err.Error(),
		})
		return
	}
	updatedTransaction, err := h.transactionService.Update(userID, id, transactionRequest)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Transaction tidak ditemukan"})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": transactions.FormatTransactionResponse(updatedTransaction),
	})
}

func parsePeriodOffset(c *gin.Context) (int, error) {
	raw := strings.TrimSpace(c.Query("period_offset"))
	if raw == "" {
		return 0, nil
	}
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < -120 || offset > 120 {
		return 0, errors.New("period_offset tidak valid (gunakan angka -120 sampai 120)")
	}
	return offset, nil
}

func parseDateRange(c *gin.Context) (time.Time, time.Time, error) {
	start, end, _, err := parseDateRangeForPeriod(c, time.Now(), 1)
	return start, end, err
}

func parseDateRangeAt(c *gin.Context, now time.Time) (time.Time, time.Time, error) {
	start, end, _, err := parseDateRangeForPeriod(c, now, 1)
	return start, end, err
}

func parseDateRangeForPeriod(c *gin.Context, now time.Time, startDay int) (time.Time, time.Time, common.PeriodInfo, error) {
	loc := common.JakartaLocation()
	day := common.NormalizePeriodStartDay(startDay)
	startParam := strings.TrimSpace(c.Query("start_date"))
	endParam := strings.TrimSpace(c.Query("end_date"))
	if startParam == "" && endParam == "" {
		offset, err := parsePeriodOffset(c)
		if err != nil {
			return time.Time{}, time.Time{}, common.PeriodInfo{}, err
		}
		start, end := common.ShiftedPeriodBoundsJakarta(now, day, offset)
		return start, end, common.BuildPeriodInfo(start, end, day), nil
	}
	if startParam == "" {
		startParam = endParam
	}
	if endParam == "" {
		endParam = startParam
	}
	startDate, err := time.ParseInLocation("2006-01-02", startParam, loc)
	if err != nil {
		return time.Time{}, time.Time{}, common.PeriodInfo{}, errors.New("start_date tidak valid, gunakan YYYY-MM-DD")
	}
	endDate, err := time.ParseInLocation("2006-01-02", endParam, loc)
	if err != nil {
		return time.Time{}, time.Time{}, common.PeriodInfo{}, errors.New("end_date tidak valid, gunakan YYYY-MM-DD")
	}
	if endDate.Before(startDate) {
		return time.Time{}, time.Time{}, common.PeriodInfo{}, errors.New("end_date tidak boleh sebelum start_date")
	}
	start := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, loc)
	end := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	return start, end, common.BuildPeriodInfo(start, end, day), nil
}
