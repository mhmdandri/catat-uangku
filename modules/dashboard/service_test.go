package dashboard

import (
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
