package reports

import "catatan-keuangan/modules/transactions"

type ReportPeriod struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Label     string `json:"label"`
	StartDay  int    `json:"start_day"`
}

type ReportAvailability struct {
	HasPersonalTransactions bool `json:"has_personal_transactions"`
	HasGroupTransactions    bool `json:"has_group_transactions"`
	HasGroups               bool `json:"has_groups"`
}

type ReportSummary struct {
	TotalIncome      float64 `json:"total_income"`
	TotalExpense     float64 `json:"total_expense"`
	NetCashflow      float64 `json:"net_cashflow"`
	SavingRate       float64 `json:"saving_rate"`
	TransactionCount int64   `json:"transaction_count"`
	TotalBalance     float64 `json:"total_balance"`
	Currency         string  `json:"currency"`
	AccountCount     int     `json:"account_count"`
}

type CategoryBreakdownItem struct {
	CategoryID       string  `json:"category_id"`
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	Color            string  `json:"color"`
	Icon             string  `json:"icon"`
	Amount           float64 `json:"amount"`
	Percentage       float64 `json:"percentage"`
	TransactionCount int64   `json:"transaction_count"`
}

type AccountReportItem struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
	Income   float64 `json:"income"`
	Expense  float64 `json:"expense"`
}

type MemberBreakdownItem struct {
	UserID           string  `json:"user_id"`
	Name             string  `json:"name"`
	Email            string  `json:"email"`
	Role             string  `json:"role"`
	TotalIncome      float64 `json:"total_income"`
	TotalExpense     float64 `json:"total_expense"`
	NetContribution  float64 `json:"net_contribution"`
	TransactionCount int64   `json:"transaction_count"`
}

type MonthlyTrendPoint struct {
	Year      int     `json:"year"`
	Month     int     `json:"month"`
	Label     string  `json:"label"`
	StartDate string  `json:"start_date,omitempty"`
	EndDate   string  `json:"end_date,omitempty"`
	Income    float64 `json:"income"`
	Expense   float64 `json:"expense"`
	Net       float64 `json:"net"`
}

type PersonalReport struct {
	Period            ReportPeriod                       `json:"period"`
	Summary           ReportSummary                      `json:"summary"`
	MonthlyTrend      []MonthlyTrendPoint                `json:"monthly_trend"`
	ExpenseByCategory []CategoryBreakdownItem            `json:"expense_by_category"`
	IncomeByCategory  []CategoryBreakdownItem            `json:"income_by_category"`
	Accounts          []AccountReportItem                `json:"accounts"`
	Transactions      []transactions.TransactionResponse `json:"transactions"`
}

type GroupReport struct {
	GroupID           string                             `json:"group_id"`
	GroupName         string                             `json:"group_name"`
	GroupType         string                             `json:"group_type"`
	Role              string                             `json:"role"`
	MemberCount       int                                `json:"member_count"`
	Period            ReportPeriod                       `json:"period"`
	Summary           ReportSummary                      `json:"summary"`
	MonthlyTrend      []MonthlyTrendPoint                `json:"monthly_trend"`
	ExpenseByCategory []CategoryBreakdownItem            `json:"expense_by_category"`
	IncomeByCategory  []CategoryBreakdownItem            `json:"income_by_category"`
	Accounts          []AccountReportItem                `json:"accounts"`
	MemberBreakdown   []MemberBreakdownItem              `json:"member_breakdown"`
	Transactions      []transactions.TransactionResponse `json:"transactions"`
}

type FinancialReportResponse struct {
	Period       ReportPeriod       `json:"period"`
	Availability ReportAvailability `json:"availability"`
	Personal     *PersonalReport    `json:"personal,omitempty"`
	Groups       []GroupReport      `json:"groups"`
}
