package dashboard

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/transactions"
	"math"
	"time"

	"github.com/google/uuid"
)

const (
	defaultMonths      = 6
	maxMonths          = 12
	recentTxLimit      = 5
	defaultColorHex    = "#6B7280"
	defaultCategoryIco = "Circle"
)

type Service interface {
	GetSummary(userID uuid.UUID, months int) (DashboardSummaryResponse, error)
}

type service struct {
	repo             Repository
	accountRepo      accounts.Repository
	userPeriodLookup func(userID uuid.UUID) int
	nowFunc          func() time.Time
}

func NewService(repo Repository, accountRepo accounts.Repository) *service {
	return &service{
		repo:        repo,
		accountRepo: accountRepo,
		nowFunc:     time.Now,
	}
}

func (s *service) WithUserPeriodLookup(fn func(userID uuid.UUID) int) *service {
	s.userPeriodLookup = fn
	return s
}

func (s *service) resolveUserPeriodStartDay(userID uuid.UUID) int {
	if s.userPeriodLookup == nil {
		return 1
	}
	return common.NormalizePeriodStartDay(s.userPeriodLookup(userID))
}

// GetSummary mengumpulkan ringkasan saldo rekening, arus kas bulanan, pengeluaran kategori, dan transaksi terbaru user.
func (s *service) GetSummary(userID uuid.UUID, months int) (DashboardSummaryResponse, error) {
	months = clampMonths(months)
	nowFn := s.nowFunc
	if nowFn == nil {
		nowFn = time.Now
	}
	startDay := s.resolveUserPeriodStartDay(userID)
	windows := common.BuildPeriodSeriesJakarta(nowFn(), startDay, months)
	currentWindow := windows[len(windows)-1]
	currentPeriodStart := currentWindow.Start
	nextPeriodStart := currentWindow.EndExclusive
	rangeStart := windows[0].Start

	userAccounts, err := s.accountRepo.FindByUserID(userID)
	if err != nil {
		return DashboardSummaryResponse{}, err
	}

	metrics, err := s.repo.GetTransactionMetrics(userID, rangeStart, nextPeriodStart)
	if err != nil {
		return DashboardSummaryResponse{}, err
	}

	categoryRows, err := s.repo.GetExpenseByCategory(userID, currentPeriodStart, nextPeriodStart)
	if err != nil {
		return DashboardSummaryResponse{}, err
	}

	recentTx, err := s.repo.GetRecentTransactions(userID, recentTxLimit)
	if err != nil {
		return DashboardSummaryResponse{}, err
	}

	return DashboardSummaryResponse{
		Period:             common.BuildPeriodInfo(currentPeriodStart, nextPeriodStart, startDay),
		AccountsSummary:    accounts.BuildAccountSummaryByCurrency(userAccounts),
		Accounts:           accounts.FormatAccountListItemResponses(userAccounts),
		CurrentMonth:       buildCurrentMonthSummary(currentPeriodStart, nextPeriodStart, metrics),
		MonthlyCashflow:    buildCashflowByWindows(windows, metrics),
		ExpenseByCategory:  formatCategoryExpenses(categoryRows),
		RecentTransactions: transactions.FormatTransactionResponses(recentTx),
	}, nil
}

func clampMonths(months int) int {
	if months <= 0 {
		return defaultMonths
	}
	if months > maxMonths {
		return maxMonths
	}
	return months
}

func buildCurrentMonthSummary(monthStart, nextMonthStart time.Time, rows []TransactionMetricRow) CurrentMonthSummary {
	var summary CurrentMonthSummary
	loc := monthStart.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		if d.Before(monthStart) || !d.Before(nextMonthStart) {
			continue
		}
		summary.TransactionCount++
		switch row.Type {
		case "income":
			summary.TotalIncome += row.TotalAmount
		case "expense":
			summary.TotalExpense += math.Abs(row.TotalAmount)
		}
	}
	summary.NetCashflow = summary.TotalIncome - summary.TotalExpense
	return summary
}

func buildCashflowByWindows(windows []common.PeriodWindow, rows []TransactionMetricRow) []MonthlyCashflowPoint {
	points := make([]MonthlyCashflowPoint, len(windows))
	for i, w := range windows {
		points[i] = MonthlyCashflowPoint{
			Year:      w.Year,
			Month:     w.Month,
			Label:     w.Label,
			StartDate: w.Start.Format("2006-01-02"),
			EndDate:   w.InclusiveEnd.Format("2006-01-02"),
		}
	}
	if len(windows) == 0 {
		return points
	}
	loc := windows[0].Start.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		for i, w := range windows {
			if !d.Before(w.Start) && d.Before(w.EndExclusive) {
				switch row.Type {
				case "income":
					points[i].Income += row.TotalAmount
				case "expense":
					points[i].Expense += math.Abs(row.TotalAmount)
				}
				break
			}
		}
	}
	return points
}

func buildMonthlyCashflow(currentMonthStart time.Time, months int, rows []TransactionMetricRow) []MonthlyCashflowPoint {
	rangeStart := currentMonthStart.AddDate(0, -(months - 1), 0)
	points := make([]MonthlyCashflowPoint, months)
	indexByKey := make(map[int]int, months)

	for i := 0; i < months; i++ {
		bucket := rangeStart.AddDate(0, i, 0)
		key := bucket.Year()*100 + int(bucket.Month())
		points[i] = MonthlyCashflowPoint{
			Year:  bucket.Year(),
			Month: int(bucket.Month()),
			Label: monthShortLabel(bucket.Month()),
		}
		indexByKey[key] = i
	}

	loc := currentMonthStart.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		key := d.Year()*100 + int(d.Month())
		idx, ok := indexByKey[key]
		if !ok {
			continue
		}
		switch row.Type {
		case "income":
			points[idx].Income += row.TotalAmount
		case "expense":
			points[idx].Expense += math.Abs(row.TotalAmount)
		}
	}

	return points
}

func formatCategoryExpenses(rows []CategoryExpenseRow) []CategoryExpensePoint {
	points := make([]CategoryExpensePoint, 0, len(rows))
	for _, row := range rows {
		color := row.Color
		if color == "" {
			color = defaultColorHex
		}
		icon := row.Icon
		if icon == "" {
			icon = defaultCategoryIco
		}
		points = append(points, CategoryExpensePoint{
			CategoryID: row.CategoryID.String(),
			Name:       row.Name,
			Color:      color,
			Icon:       icon,
			Amount:     row.Amount,
		})
	}
	return points
}

func monthShortLabel(m time.Month) string {
	labels := [...]string{
		"Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
	}
	idx := int(m) - 1
	if idx < 0 || idx >= len(labels) {
		return m.String()
	}
	return labels[idx]
}
