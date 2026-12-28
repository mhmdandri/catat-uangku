package reports

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TrendMetricRow struct {
	Date        time.Time
	Type        string
	TotalAmount float64
}

type Repository interface {
	CountPersonalTransactions(userID uuid.UUID) (int64, error)
	CountGroupTransactions(groupIDs []uuid.UUID, userID uuid.UUID) (int64, error)
	GetPersonalAccounts(userID uuid.UUID) ([]accounts.Account, error)
	GetGroupAccounts(groupID, userID uuid.UUID) ([]accounts.Account, error)
	GetPersonalTransactions(userID uuid.UUID, startDate, endDate time.Time) ([]transactions.Transactions, error)
	GetGroupTransactions(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]transactions.Transactions, error)
	GetPersonalTrendMetrics(userID uuid.UUID, startDate, endDate time.Time) ([]TrendMetricRow, error)
	GetGroupTrendMetrics(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]TrendMetricRow, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *repository {
	return &repository{db: db}
}

func (r *repository) CountPersonalTransactions(userID uuid.UUID) (int64, error) {
	var count int64
	err := r.db.Model(&transactions.Transactions{}).
		Where("scope = ? AND created_by_user_id = ? AND is_transfer = ?", "personal", userID, false).
		Count(&count).Error
	return count, err
}

func (r *repository) CountGroupTransactions(groupIDs []uuid.UUID, userID uuid.UUID) (int64, error) {
	if len(groupIDs) == 0 {
		return 0, nil
	}
	var count int64
	err := r.db.Model(&transactions.Transactions{}).
		Where("transactions.scope = ? AND transactions.group_id IN ? AND transactions.is_transfer = ?", "group", groupIDs, false).
		Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), userID).
		Count(&count).Error
	return count, err
}

func (r *repository) GetPersonalAccounts(userID uuid.UUID) ([]accounts.Account, error) {
	var list []accounts.Account
	err := r.db.Model(&accounts.Account{}).
		Scopes(accounts.WithBalance).
		Where("accounts.scope = ? AND accounts.owner_user_id = ?", "personal", userID).
		Order("accounts.created_at ASC").
		Find(&list).Error
	return list, err
}

func (r *repository) GetGroupAccounts(groupID, userID uuid.UUID) ([]accounts.Account, error) {
	var list []accounts.Account
	err := r.db.Model(&accounts.Account{}).
		Scopes(accounts.WithBalance).
		Where("accounts.scope = ? AND accounts.group_id = ? AND (accounts.is_shared = ? OR accounts.owner_user_id = ?)", "group", groupID, true, userID).
		Order("accounts.created_at ASC").
		Find(&list).Error
	return list, err
}

func (r *repository) GetPersonalTransactions(userID uuid.UUID, startDate, endDate time.Time) ([]transactions.Transactions, error) {
	var list []transactions.Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where("scope = ? AND created_by_user_id = ? AND date >= ? AND date < ? AND is_transfer = ?", "personal", userID, startDate, endDate, false).
		Order("date DESC, created_at DESC").
		Find(&list).Error
	return list, err
}

func (r *repository) GetGroupTransactions(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]transactions.Transactions, error) {
	var list []transactions.Transactions
	err := r.db.
		Preload("Category").
		Preload("TransactionLines").
		Preload("TransactionLines.Accounts").
		Preload("Attachments").
		Where("transactions.scope = ? AND transactions.group_id = ? AND transactions.date >= ? AND transactions.date < ? AND transactions.is_transfer = ?", "group", groupID, startDate, endDate, false).
		Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), userID).
		Order("transactions.date DESC, transactions.created_at DESC").
		Find(&list).Error
	return list, err
}

func (r *repository) GetPersonalTrendMetrics(userID uuid.UUID, startDate, endDate time.Time) ([]TrendMetricRow, error) {
	var rows []TrendMetricRow
	err := r.db.Table("transactions").
		Select("date, type, total_amount").
		Where("scope = ? AND created_by_user_id = ? AND date >= ? AND date < ? AND is_transfer = ?", "personal", userID, startDate, endDate, false).
		Scan(&rows).Error
	return rows, err
}

func (r *repository) GetGroupTrendMetrics(groupID, userID uuid.UUID, startDate, endDate time.Time) ([]TrendMetricRow, error) {
	var rows []TrendMetricRow
	err := r.db.Table("transactions").
		Select("transactions.date, transactions.type, transactions.total_amount").
		Where("transactions.scope = ? AND transactions.group_id = ? AND transactions.date >= ? AND transactions.date < ? AND transactions.is_transfer = ?", "group", groupID, startDate, endDate, false).
		Where(common.SQLNotUsingOtherPrivateGroupAccount("transactions"), userID).
		Scan(&rows).Error
	return rows, err
}
