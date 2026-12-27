package dashboard

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
)

type CurrentMonthSummary struct {
	TotalIncome      float64 `json:"total_income"`
	TotalExpense     float64 `json:"total_expense"`
	NetCashflow      float64 `json:"net_cashflow"`
	TransactionCount int64   `json:"transaction_count"`
}

type MonthlyCashflowPoint struct {
	Year      int     `json:"year"`
	Month     int     `json:"month"`
	Label     string  `json:"label"`
	StartDate string  `json:"start_date,omitempty"`
	EndDate   string  `json:"end_date,omitempty"`
	Income    float64 `json:"income"`
	Expense   float64 `json:"expense"`
}

type CategoryExpensePoint struct {
	CategoryID string  `json:"category_id"`
	Name       string  `json:"name"`
	Color      string  `json:"color"`
	Icon       string  `json:"icon"`
	Amount     float64 `json:"amount"`
}

type DashboardSummaryResponse struct {
	Period             common.PeriodInfo                  `json:"period"`
	AccountsSummary    []accounts.AccountSummaryResponse  `json:"accounts_summary"`
	Accounts           []accounts.AccountListItemResponse `json:"accounts"`
	CurrentMonth       CurrentMonthSummary                `json:"current_month"`
	MonthlyCashflow    []MonthlyCashflowPoint             `json:"monthly_cashflow"`
	ExpenseByCategory  []CategoryExpensePoint             `json:"expense_by_category"`
	RecentTransactions []transactions.TransactionResponse `json:"recent_transactions"`
}
