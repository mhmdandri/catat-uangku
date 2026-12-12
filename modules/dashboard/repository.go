package dashboard

import (
	"catatan-keuangan/modules/transactions"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TransactionMetricRow struct {
	Date        time.Time
	Type        string
	TotalAmount float64
}

type CategoryExpenseRow struct {
	CategoryID uuid.UUID
	Name       string
	Color      string
	Icon       string
	Amount     float64
}

type Repository interface {
	GetTransactionMetrics(userID uuid.UUID, startDate, endDate time.Time) ([]TransactionMetricRow, error)
	GetExpenseByCategory(userID uuid.UUID, startDate, endDate time.Time) ([]CategoryExpenseRow, error)
	GetRecentTransactions(userID uuid.UUID, limit int) ([]transactions.Transactions, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db: db}
}

func (r *repository) GetTransactionMetrics(userID uuid.UUID, startDate, endDate time.Time) ([]TransactionMetricRow, error) {
	var rows []TransactionMetricRow
	err := r.db.Table("transactions").
		Select("date, type, total_amount").
		Where("created_by_user_id = ? AND date >= ? AND date < ? AND is_transfer = ?", userID, startDate, endDate, false).
		Scan(&rows).Error
	return rows, err
}

func (r *repository) GetExpenseByCategory(userID uuid.UUID, startDate, endDate time.Time) ([]CategoryExpenseRow, error) {
	var rows []CategoryExpenseRow
	err := r.db.Table("transactions t").
		Select("c.id AS category_id, c.name AS name, COALESCE(NULLIF(c.color, ''), '#6B7280') AS color, COALESCE(NULLIF(c.icon, ''), 'Circle') AS icon, COALESCE(SUM(ABS(t.total_amount)), 0) AS amount").
		Joins("JOIN categories c ON c.id = t.category_id").
		Where("t.created_by_user_id = ? AND t.type = ? AND t.date >= ? AND t.date < ? AND t.is_transfer = ?", userID, "expense", startDate, endDate, false).
		Group("c.id, c.name, c.color, c.icon").
		Order("amount DESC").
		Scan(&rows).Error
	return rows, err
}

func (r *repository) GetRecentTransactions(userID uuid.UUID, limit int) ([]transactions.Transactions, error) {
	if limit <= 0 {
		limit = 5
	}
	var list []transactions.Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where("created_by_user_id = ?", userID).
		Order("date DESC, created_at DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}
