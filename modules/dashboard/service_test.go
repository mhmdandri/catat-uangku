package dashboard

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/transactions"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestClampMonths(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{0, 6},
		{-3, 6},
		{1, 1},
		{6, 6},
		{12, 12},
		{24, 12},
	}
	for _, tc := range cases {
		if got := clampMonths(tc.in); got != tc.want {
			t.Fatalf("clampMonths(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestBuildCurrentMonthSummaryAndCashflowAcrossYearBoundary(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	currentMonthStart := time.Date(2027, time.January, 1, 0, 0, 0, 0, loc)
	nextMonthStart := currentMonthStart.AddDate(0, 1, 0)

	rows := []TransactionMetricRow{
		{Date: time.Date(2026, time.August, 15, 10, 0, 0, 0, loc), Type: "income", TotalAmount: 5000000},
		{Date: time.Date(2026, time.August, 20, 10, 0, 0, 0, loc), Type: "expense", TotalAmount: -1200000},
		{Date: time.Date(2026, time.December, 31, 23, 0, 0, 0, loc), Type: "expense", TotalAmount: 300000},
		{Date: time.Date(2027, time.January, 2, 9, 0, 0, 0, loc), Type: "income", TotalAmount: 8000000},
		{Date: time.Date(2027, time.January, 5, 12, 0, 0, 0, loc), Type: "expense", TotalAmount: 250000},
		{Date: time.Date(2027, time.February, 1, 0, 0, 0, 0, loc), Type: "income", TotalAmount: 9999999},
	}

	cm := buildCurrentMonthSummary(currentMonthStart, nextMonthStart, rows)
	if cm.TotalIncome != 8000000 || cm.TotalExpense != 250000 || cm.NetCashflow != 7750000 || cm.TransactionCount != 2 {
		t.Fatalf("unexpected current month summary: %+v", cm)
	}

	cashflow := buildMonthlyCashflow(currentMonthStart, 6, rows)
	if len(cashflow) != 6 {
		t.Fatalf("expected 6 monthly points, got %d", len(cashflow))
	}
	wantLabels := []string{"Agu", "Sep", "Okt", "Nov", "Des", "Jan"}
	for i, want := range wantLabels {
		if cashflow[i].Label != want {
			t.Fatalf("point[%d].Label = %q, want %q", i, cashflow[i].Label, want)
		}
	}
	if cashflow[0].Income != 5000000 || cashflow[0].Expense != 1200000 {
		t.Fatalf("unexpected Aug cashflow: %+v", cashflow[0])
	}
	if cashflow[1].Income != 0 || cashflow[1].Expense != 0 {
		t.Fatalf("expected empty Sep cashflow to be 0, got %+v", cashflow[1])
	}
	if cashflow[4].Expense != 300000 {
		t.Fatalf("unexpected Dec expense: %+v", cashflow[4])
	}
	if cashflow[5].Income != 8000000 || cashflow[5].Expense != 250000 {
		t.Fatalf("unexpected Jan cashflow: %+v", cashflow[5])
	}
}

func TestFormatCategoryExpensesDefaults(t *testing.T) {
	catID := uuid.New()
	points := formatCategoryExpenses([]CategoryExpenseRow{
		{CategoryID: catID, Name: "Makanan", Color: "", Icon: "", Amount: 450000},
	})
	if len(points) != 1 {
		t.Fatalf("expected 1 point, got %d", len(points))
	}
	if points[0].Color != defaultColorHex || points[0].Icon != defaultCategoryIco {
		t.Fatalf("expected fallback color/icon, got %+v", points[0])
	}
	if points[0].CategoryID != catID.String() || points[0].Amount != 450000 {
		t.Fatalf("unexpected formatted category point: %+v", points[0])
	}
}

type stubDashRepo struct {
	metricsStart  time.Time
	metricsEnd    time.Time
	categoryStart time.Time
	categoryEnd   time.Time
	metrics       []TransactionMetricRow
}

func (r *stubDashRepo) GetTransactionMetrics(_ uuid.UUID, startDate, endDate time.Time) ([]TransactionMetricRow, error) {
	r.metricsStart = startDate
	r.metricsEnd = endDate
	return r.metrics, nil
}

func (r *stubDashRepo) GetExpenseByCategory(_ uuid.UUID, startDate, endDate time.Time) ([]CategoryExpenseRow, error) {
	r.categoryStart = startDate
	r.categoryEnd = endDate
	return nil, nil
}

func (r *stubDashRepo) GetRecentTransactions(uuid.UUID, int) ([]transactions.Transactions, error) {
	return nil, nil
}

type stubDashAccountRepo struct{}

func (r *stubDashAccountRepo) Create(a accounts.Account) (accounts.Account, error) { return a, nil }
func (r *stubDashAccountRepo) Update(a accounts.Account) (accounts.Account, error) { return a, nil }
func (r *stubDashAccountRepo) FindByID(uuid.UUID) (accounts.Account, error) {
	return accounts.Account{}, nil
}
func (r *stubDashAccountRepo) Delete(a accounts.Account) (accounts.Account, error) { return a, nil }
func (r *stubDashAccountRepo) FindByUserID(uuid.UUID) ([]accounts.Account, error) {
	return nil, nil
}

func TestGetSummaryMonthBoundaryAcrossUTCAndJakarta(t *testing.T) {
	prevLocal := time.Local
	t.Cleanup(func() { time.Local = prevLocal })

	// 2026-03-31 18:00 UTC == 2026-04-01 01:00 Asia/Jakarta (already April in WIB!)
	edgeInstant := time.Date(2026, time.March, 31, 18, 0, 0, 0, time.UTC)

	runInLoc := func(loc *time.Location) (time.Time, time.Time, time.Time, time.Time, CurrentMonthSummary) {
		time.Local = loc
		repo := &stubDashRepo{
			metrics: []TransactionMetricRow{
				// 2026-03-31 23:30 WIB (16:30 UTC) -> March in Jakarta
				{Date: time.Date(2026, time.March, 31, 16, 30, 0, 0, time.UTC), Type: "expense", TotalAmount: 100000},
				// 2026-04-01 00:30 WIB (2026-03-31 17:30 UTC) -> April in Jakarta
				{Date: time.Date(2026, time.March, 31, 17, 30, 0, 0, time.UTC), Type: "income", TotalAmount: 500000},
			},
		}
		svc := NewService(repo, &stubDashAccountRepo{})
		svc.nowFunc = func() time.Time { return edgeInstant }

		resp, err := svc.GetSummary(uuid.New(), 6)
		if err != nil {
			t.Fatalf("GetSummary failed: %v", err)
		}
		return repo.categoryStart, repo.categoryEnd, repo.metricsStart, repo.metricsEnd, resp.CurrentMonth
	}

	utcCatStart, utcCatEnd, utcMetStart, utcMetEnd, utcCM := runInLoc(time.UTC)
	jktLoc := time.FixedZone("Asia/Jakarta", 7*3600)
	jktCatStart, jktCatEnd, jktMetStart, jktMetEnd, jktCM := runInLoc(jktLoc)

	wantAprilStartUTC := time.Date(2026, time.March, 31, 17, 0, 0, 0, time.UTC)
	wantMayStartUTC := time.Date(2026, time.April, 30, 17, 0, 0, 0, time.UTC)

	if !utcCatStart.Equal(wantAprilStartUTC) || !utcCatEnd.Equal(wantMayStartUTC) {
		t.Fatalf("UTC container got [%s, %s), want [%s, %s)", utcCatStart, utcCatEnd, wantAprilStartUTC, wantMayStartUTC)
	}
	if !utcCatStart.Equal(jktCatStart) || !utcCatEnd.Equal(jktCatEnd) || !utcMetStart.Equal(jktMetStart) || !utcMetEnd.Equal(jktMetEnd) {
		t.Fatalf("UTC and Jakarta bounds differ: utc=[%s,%s) jkt=[%s,%s)", utcCatStart, utcCatEnd, jktCatStart, jktCatEnd)
	}
	if utcCM.TotalIncome != 500000 || utcCM.TotalExpense != 0 || utcCM.TransactionCount != 1 || utcCM != jktCM {
		t.Fatalf("unexpected current month summary utc=%+v jkt=%+v", utcCM, jktCM)
	}
}

func TestGetSummaryCustomPeriodStartDay(t *testing.T) {
	loc := time.FixedZone("Asia/Jakarta", 7*3600)
	now := time.Date(2026, time.December, 27, 12, 0, 0, 0, loc)
	repo := &stubDashRepo{
		metrics: []TransactionMetricRow{
			// 2026-12-25 -> previous period (26 Nov - 25 Des)
			{Date: time.Date(2026, time.December, 25, 10, 0, 0, 0, loc), Type: "expense", TotalAmount: 200000},
			// 2026-12-26 -> current period (26 Des 2026 - 25 Jan 2027)
			{Date: time.Date(2026, time.December, 26, 10, 0, 0, 0, loc), Type: "income", TotalAmount: 5000000},
		},
	}
	svc := NewService(repo, &stubDashAccountRepo{}).WithUserPeriodLookup(func(uuid.UUID) int { return 26 })
	svc.nowFunc = func() time.Time { return now }

	resp, err := svc.GetSummary(uuid.New(), 6)
	if err != nil {
		t.Fatalf("GetSummary failed: %v", err)
	}
	if resp.Period.StartDate != "2026-12-26" || resp.Period.EndDate != "2027-01-25" || resp.Period.StartDay != 26 {
		t.Fatalf("unexpected dashboard period: %+v", resp.Period)
	}
	if resp.CurrentMonth.TotalIncome != 5000000 || resp.CurrentMonth.TotalExpense != 0 || resp.CurrentMonth.TransactionCount != 1 {
		t.Fatalf("unexpected custom-period current month summary: %+v", resp.CurrentMonth)
	}
	if len(resp.MonthlyCashflow) != 6 || resp.MonthlyCashflow[5].Label != "Des-Jan" || resp.MonthlyCashflow[4].Expense != 200000 || resp.MonthlyCashflow[5].Income != 5000000 {
		t.Fatalf("unexpected custom-period monthly cashflow: %+v", resp.MonthlyCashflow)
	}
}
