package transactions

import (
	"catatan-keuangan/modules/common"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Repository interface {
	Create(transaction Transactions) (Transactions, error)
	FindByID(ID uuid.UUID) (Transactions, error)
	FindAllByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	Delete(ID uuid.UUID) error
	Update(ID uuid.UUID, transaction Transactions) (Transactions, error)
	GetTransactionByAccountID(accountID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByUserIDPaginated(userID uuid.UUID, startDate, endDate time.Time, txType, scope, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error)
	GetTransactionByGroupID(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error)
	GetTransactionByGroupIDPaginated(groupID, userID uuid.UUID, startDate, endDate time.Time, txType, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db}
}

func (r *repository) Create(transaction Transactions) (Transactions, error) {
	err := r.db.Create(&transaction).Error
	return transaction, err
}

func (r *repository) FindByID(ID uuid.UUID) (Transactions, error) {
	var transaction Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		First(&transaction, "id = ?", ID).Error
	return transaction, err
}

func (r *repository) FindAllByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	var transactions []Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Joins("LEFT JOIN group_members gm ON gm.group_id = transactions.group_id AND gm.user_id = ? AND gm.is_active = true", userID).
		Where("transactions.date >= ? AND transactions.date < ?", startDate, endDate).
		Where("(transactions.scope = ? AND transactions.created_by_user_id = ?) OR (transactions.scope = ? AND gm.user_id IS NOT NULL)", "personal", userID, "group").
		Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), userID).
		Order("transactions.created_at DESC").
		Find(&transactions).Error
	return transactions, err
}

func (r *repository) Update(ID uuid.UUID, transaction Transactions) (Transactions, error) {
	err := r.db.Model(&Transactions{}).
		Where("id = ?", ID).
		Select("group_id", "category_id", "title", "type", "total_amount", "scope", "description").
		Updates(&transaction).Error
	return transaction, err
}

func (r *repository) GetTransactionByAccountID(accountID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	var transactions []Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Joins("JOIN transaction_lines tl ON tl.transaction_id = transactions.id").
		Where("tl.account_id = ? AND transactions.date >= ? AND transactions.date < ?", accountID, startDate, endDate).
		Select("transactions.*").
		Order("created_at desc").
		Find(&transactions).Error
	return transactions, err
}

func (r *repository) GetTransactionByGroupID(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	var transactions []Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where("transactions.group_id = ? AND transactions.date >= ? AND transactions.date < ?", groupID, startDate, endDate).
		Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), userID).
		Order("transactions.created_at DESC").
		Find(&transactions).Error
	return transactions, err
}

func (r *repository) GetTransactionByGroupIDPaginated(groupID, userID uuid.UUID, startDate, endDate time.Time, txType, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	return r.getScopedTransactionsPaginated("group_id", groupID, userID, startDate, endDate, txType, "", search, page, limit)
}

func (r *repository) GetTransactionByUserIDPaginated(userID uuid.UUID, startDate, endDate time.Time, txType, scope, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	return r.getScopedTransactionsPaginated("created_by_user_id", userID, userID, startDate, endDate, txType, scope, search, page, limit)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *repository) getScopedTransactionsPaginated(scopeCol string, scopeID, viewerUserID uuid.UUID, startDate, endDate time.Time, txType, txScope, search string, page, limit int) ([]Transactions, TransactionSummary, int64, error) {
	type summaryRow struct {
		Type        string
		Count       int64
		TotalAmount float64
	}
	var summaryRows []summaryRow
	summaryQuery := r.db.Model(&Transactions{}).
		Select("transactions.type, COUNT(*) AS count, COALESCE(SUM(CASE WHEN transactions.type = 'expense' THEN ABS(transactions.total_amount) ELSE transactions.total_amount END), 0) AS total_amount").
		Where("transactions.date >= ? AND transactions.date < ? AND transactions.is_transfer = ?", startDate, endDate, false)
	if scopeCol == "group_id" {
		summaryQuery = summaryQuery.
			Where("transactions.group_id = ?", scopeID).
			Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), viewerUserID)
	} else {
		summaryQuery = summaryQuery.Where(common.SQLUserVisibleTransactionScope("transactions"), viewerUserID, viewerUserID, viewerUserID)
	}
	if txScope == "personal" || txScope == "group" {
		summaryQuery = summaryQuery.Where("transactions.scope = ?", txScope)
	}
	if err := summaryQuery.
		Group("transactions.type").
		Scan(&summaryRows).Error; err != nil {
		return nil, TransactionSummary{}, 0, err
	}

	var summary TransactionSummary
	var filteredCount int64
	for _, row := range summaryRows {
		summary.TotalCount += row.Count
		switch row.Type {
		case "income":
			summary.TotalIncome += row.TotalAmount
		case "expense":
			summary.TotalExpense += row.TotalAmount
		}
	}

	categoryRows := make([]CategoryExpenseSummary, 0)
	categoryQuery := r.db.Table("transactions t").
		Select("c.id AS category_id, c.name AS name, COALESCE(NULLIF(c.color, ''), '#6B7280') AS color, COALESCE(NULLIF(c.icon, ''), 'Circle') AS icon, COALESCE(SUM(ABS(t.total_amount)), 0) AS amount").
		Joins("JOIN categories c ON c.id = t.category_id").
		Where("t.type = ? AND t.date >= ? AND t.date < ? AND t.is_transfer = ?", "expense", startDate, endDate, false)
	if scopeCol == "group_id" {
		categoryQuery = categoryQuery.
			Where("t.group_id = ?", scopeID).
			Where(common.SQLNotUsingOtherPrivateGroupAccount("t"), viewerUserID)
	} else {
		categoryQuery = categoryQuery.Where(common.SQLUserVisibleTransactionScope("t"), viewerUserID, viewerUserID, viewerUserID)
	}
	if txScope == "personal" || txScope == "group" {
		categoryQuery = categoryQuery.Where("t.scope = ?", txScope)
	}
	if err := categoryQuery.
		Group("c.id, c.name, c.color, c.icon").
		Order("amount DESC").
		Scan(&categoryRows).Error; err != nil {
		return nil, TransactionSummary{}, 0, err
	}
	summary.ExpenseByCategory = categoryRows

	// List query: include transfers so they remain visible in transaction history.
	dataQuery := r.db.Model(&Transactions{}).
		Where("transactions.date >= ? AND transactions.date < ?", startDate, endDate)
	if scopeCol == "group_id" {
		dataQuery = dataQuery.
			Where("transactions.group_id = ?", scopeID).
			Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), viewerUserID)
	} else {
		dataQuery = dataQuery.Where(common.SQLUserVisibleTransactionScope("transactions"), viewerUserID, viewerUserID, viewerUserID)
	}
	if txType == "income" || txType == "expense" {
		dataQuery = dataQuery.Where("transactions.type = ?", txType)
	}
	if txScope == "personal" || txScope == "group" {
		dataQuery = dataQuery.Where("transactions.scope = ?", txScope)
	}

	trimmedSearch := strings.TrimSpace(search)
	if trimmedSearch != "" {
		pattern := "%" + likeEscaper.Replace(strings.ToLower(trimmedSearch)) + "%"
		if scopeCol == "group_id" {
			searchClause := `(LOWER(COALESCE(transactions.title, '')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(transactions.description, '')) LIKE ? ESCAPE '\' OR CAST(transactions.total_amount AS TEXT) LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM categories c WHERE c.id = transactions.category_id AND LOWER(COALESCE(c.name, '')) LIKE ? ESCAPE '\') OR EXISTS (SELECT 1 FROM transaction_lines tl JOIN accounts a ON a.id = tl.account_id WHERE tl.transaction_id = transactions.id AND LOWER(COALESCE(a.name, '')) LIKE ? ESCAPE '\') OR EXISTS (SELECT 1 FROM users u WHERE u.id = transactions.created_by_user_id AND LOWER(COALESCE(u.name, '')) LIKE ? ESCAPE '\'))`
			dataQuery = dataQuery.Where(searchClause, pattern, pattern, pattern, pattern, pattern, pattern)
		} else {
			searchClause := `(LOWER(COALESCE(transactions.title, '')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(transactions.description, '')) LIKE ? ESCAPE '\' OR CAST(transactions.total_amount AS TEXT) LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM categories c WHERE c.id = transactions.category_id AND LOWER(COALESCE(c.name, '')) LIKE ? ESCAPE '\') OR EXISTS (SELECT 1 FROM transaction_lines tl JOIN accounts a ON a.id = tl.account_id WHERE tl.transaction_id = transactions.id AND LOWER(COALESCE(a.name, '')) LIKE ? ESCAPE '\'))`
			dataQuery = dataQuery.Where(searchClause, pattern, pattern, pattern, pattern, pattern)
		}
	}

	// Isolate statement state so Count and Find do not share mutable GORM clauses.
	baseQuery := dataQuery.Session(&gorm.Session{})

	// Pagination count must match the displayed history, including transfer rows.
	if err := baseQuery.Count(&filteredCount).Error; err != nil {
		return nil, TransactionSummary{}, 0, err
	}

	var transactions []Transactions
	offset := (page - 1) * limit
	err := baseQuery.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Order("date DESC, created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&transactions).Error
	if err != nil {
		return nil, TransactionSummary{}, 0, err
	}

	return transactions, summary, filteredCount, nil
}

func (r *repository) GetTransactionByUserID(userID uuid.UUID, startDate, endDate time.Time) ([]Transactions, error) {
	var transactions []Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where("transactions.date >= ? AND transactions.date < ?", startDate, endDate).
		Where(common.SQLUserVisibleTransactionScope("transactions"), userID, userID, userID).
		Order("transactions.created_at DESC").
		Find(&transactions).Error
	return transactions, err
}

func (r *repository) Delete(ID uuid.UUID) error {
	return r.db.Delete(&Transactions{}, "id = ?", ID).Error
}
