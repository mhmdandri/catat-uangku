package assistant

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"catatan-keuangan/modules/common"

	"github.com/google/uuid"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 0.05
}

func TestComputeChange(t *testing.T) {
	// Realistic "Budi" fixture: Des 4.693.600 vs Nov 3.300.000 = +42,2%.
	change := computeChange(4693600, 3300000)
	if !almostEqual(change.Amount, 1393600) {
		t.Fatalf("expected amount 1393600, got %v", change.Amount)
	}
	if change.Percent == nil || !almostEqual(*change.Percent, 42.2) {
		t.Fatalf("expected percent 42.2, got %v", change.Percent)
	}

	zeroPrev := computeChange(150000, 0)
	if zeroPrev.Percent != nil {
		t.Fatalf("expected nil percent when previous is 0, got %v", *zeroPrev.Percent)
	}
	if !almostEqual(zeroPrev.Amount, 150000) {
		t.Fatalf("expected amount 150000, got %v", zeroPrev.Amount)
	}
}

func TestComputeDailyAverage(t *testing.T) {
	if got := computeDailyAverage(1051400, 30); !almostEqual(got, 35046.7) {
		t.Fatalf("expected 35046.7, got %v", got)
	}
	if got := computeDailyAverage(1269700, 30); !almostEqual(got, 42323.3) {
		t.Fatalf("expected 42323.3, got %v", got)
	}
	if got := computeDailyAverage(100000, 0); got != 0 {
		t.Fatalf("expected 0 for zero days, got %v", got)
	}
	// "Budi" mid-period scenario: 6 days elapsed, spent Rp553.500.
	if got := computeDailyAverage(553500, 6); !almostEqual(got, 92250) {
		t.Fatalf("expected 92250, got %v", got)
	}
}

func TestComputeExpenseForecast(t *testing.T) {
	daily, projected, remaining := computeExpenseForecast(553500, 6, 31)
	if !almostEqual(daily, 92250) {
		t.Fatalf("expected daily 92250, got %v", daily)
	}
	if !almostEqual(projected, 2859750) {
		t.Fatalf("expected projected 2859750, got %v", projected)
	}
	if !almostEqual(remaining, 2306250) {
		t.Fatalf("expected remaining 2306250, got %v", remaining)
	}

	// Last day of period: remaining must be 0 and projection equals spend.
	_, projectedLast, remainingLast := computeExpenseForecast(4693600, 30, 30)
	if !almostEqual(projectedLast, 4693600) || !almostEqual(remainingLast, 0) {
		t.Fatalf("unexpected last-day projection: projected=%v remaining=%v", projectedLast, remainingLast)
	}

	// Zero spend must never produce NaN/Inf.
	dailyZero, projectedZero, remainingZero := computeExpenseForecast(0, 10, 31)
	if dailyZero != 0 || projectedZero != 0 || remainingZero != 0 {
		t.Fatalf("expected zero forecast, got %v %v %v", dailyZero, projectedZero, remainingZero)
	}
}

func TestForecastReliability(t *testing.T) {
	if got := forecastReliability(4, 3); got != "low" {
		t.Fatalf("expected low for early period, got %q", got)
	}
	if got := forecastReliability(6, 0); got != "low" {
		t.Fatalf("expected low without history, got %q", got)
	}
	if got := forecastReliability(6, 3); got != "medium" {
		t.Fatalf("expected medium, got %q", got)
	}
	if got := forecastReliability(10, 3); got != "high" {
		t.Fatalf("expected high, got %q", got)
	}
}

func TestDaysHelpersUseWIB(t *testing.T) {
	loc := common.JakartaLocation()
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, loc)
	end := time.Date(2027, 1, 25, 0, 0, 0, 0, loc)
	if got := daysBetween(start, end); got != 31 {
		t.Fatalf("expected 31 days, got %d", got)
	}
	now := time.Date(2026, 12, 30, 23, 30, 0, 0, loc)
	if got := daysElapsedInclusive(start, now); got != 6 {
		t.Fatalf("expected 6 elapsed days (25-30 Dec), got %d", got)
	}
}

func TestCompareExpenseCategoriesSelectsCategoriesCorrectly(t *testing.T) {
	catBelanja := uuid.New().String()
	catDapur := uuid.New().String()
	catJajan := uuid.New().String()
	catTagihan := uuid.New().String()
	catHiburan := uuid.New().String()
	row := func(id, name string, amount float64, txType string) analyticsTxRow {
		return analyticsTxRow{CategoryID: id, CategoryName: name, TotalAmount: amount, Type: txType}
	}
	current := []analyticsTxRow{
		row(catBelanja, "Belanja Bulanan", 612500, "expense"),
		row(catBelanja, "Belanja Bulanan", 438900, "expense"),
		row(catDapur, "Dapur", 218300, "expense"),
		row(catJajan, "Jajan", 146000, "expense"),
		row(catTagihan, "Tagihan Rumah", 1093900, "expense"),
		row(catTagihan, "Tagihan Rumah", 8500000, "income"), // income must be ignored
	}
	previous := []analyticsTxRow{
		row(catBelanja, "Belanja Bulanan", 950000, "expense"),
		row(catDapur, "Dapur", 250000, "expense"),
		row(catTagihan, "Tagihan Rumah", 900000, "expense"),
		row(catHiburan, "Hiburan", 100000, "expense"),
	}
	res := compareExpenseCategories(current, previous)
	increases := res["top_increases"].([]categoryComparison)
	decreases := res["top_decreases"].([]categoryComparison)
	newCats := res["new_categories"].([]map[string]any)

	if len(increases) != 2 {
		t.Fatalf("expected 2 increases, got %d: %+v", len(increases), increases)
	}
	if increases[0].Name != "Tagihan Rumah" || !almostEqual(increases[0].Delta, 193900) {
		t.Fatalf("expected top increase Tagihan Rumah +193900, got %+v", increases[0])
	}
	if increases[1].Name != "Belanja Bulanan" || !almostEqual(increases[1].Delta, 101400) {
		t.Fatalf("expected second increase Belanja Bulanan +101400, got %+v", increases[1])
	}
	if len(decreases) != 2 {
		t.Fatalf("expected 2 decreases, got %d: %+v", len(decreases), decreases)
	}
	if decreases[0].Name != "Hiburan" || !almostEqual(decreases[0].Delta, -100000) {
		t.Fatalf("expected top decrease Hiburan -100000, got %+v", decreases[0])
	}
	if decreases[1].Name != "Dapur" || !almostEqual(decreases[1].Delta, -31700) {
		t.Fatalf("expected second decrease Dapur -31700, got %+v", decreases[1])
	}
	if len(newCats) != 1 || newCats[0]["name"] != "Jajan" || !almostEqual(newCats[0]["current"].(float64), 146000) {
		t.Fatalf("expected new category Jajan 146000, got %+v", newCats)
	}
}

func TestSummarizeTrendExpense(t *testing.T) {
	completed := []trendPeriod{
		{Label: "Sep", Expense: 2498000},
		{Label: "Okt", Expense: 2514000},
		{Label: "Nov", Expense: 3300000},
	}
	stats := summarizeTrendExpense(completed)
	if stats["completed_period_count"] != 3 {
		t.Fatalf("expected 3 completed periods, got %v", stats["completed_period_count"])
	}
	if !almostEqual(stats["average"].(float64), 2770666.7) {
		t.Fatalf("unexpected average: %v", stats["average"])
	}
	if stats["direction"] != "up" {
		t.Fatalf("expected up, got %v", stats["direction"])
	}
	change := stats["change_from_previous"].(changeSummary)
	if !almostEqual(change.Amount, 786000) || change.Percent == nil || !almostEqual(*change.Percent, 31.3) {
		t.Fatalf("unexpected change: %+v", change)
	}

	one := summarizeTrendExpense(completed[:1])
	if one["direction"] != "insufficient_data" {
		t.Fatalf("expected insufficient_data for one completed period, got %v", one["direction"])
	}
	flat := summarizeTrendExpense([]trendPeriod{
		{Label: "Okt", Expense: 1000000},
		{Label: "Nov", Expense: 1000400},
	})
	if flat["direction"] != "flat" {
		t.Fatalf("expected flat for tiny change, got %v", flat["direction"])
	}
}

func TestStarterAndFollowUpPrompts(t *testing.T) {
	fallback := buildStarterPrompts(false, false, false)
	if len(fallback) != 2 || fallback[0] != "Apa yang bisa Nata bantu?" {
		t.Fatalf("unexpected fallback prompts: %+v", fallback)
	}

	prompts := buildStarterPrompts(true, true, true)
	if len(prompts) > 4 {
		t.Fatalf("expected max 4 prompts, got %d: %+v", len(prompts), prompts)
	}
	seen := map[string]bool{}
	for _, p := range prompts {
		if seen[p] {
			t.Fatalf("duplicate prompt: %q", p)
		}
		seen[p] = true
	}
	if prompts[len(prompts)-1] != "Catat pengeluaran " {
		t.Fatalf("action prompt must be last with trailing space, got %+v", prompts)
	}
	if !seen["Bandingkan periode ini dengan sebelumnya"] {
		t.Fatalf("expected comparison starter prompt, got %+v", prompts)
	}

	noAccount := buildStarterPrompts(false, false, true)
	for _, p := range noAccount {
		if strings.HasPrefix(p, "Cek saldo") || strings.HasPrefix(p, "Catat ") {
			t.Fatalf("unexpected account-dependent prompt without accounts: %+v", noAccount)
		}
	}

	followCompare := BuildSuggestedPrompts([]string{"compare_periods"}, 0)
	if len(followCompare) != 3 {
		t.Fatalf("expected 3 compare follow-ups, got %+v", followCompare)
	}
	if followCompare[0] != "Lihat tren beberapa periode" {
		t.Fatalf("unexpected compare follow-ups: %+v", followCompare)
	}
	followDraft := BuildSuggestedPrompts([]string{"compare_periods"}, 1)
	if len(followDraft) != 2 || followDraft[0] != "Lihat transaksi terbaru" {
		t.Fatalf("unexpected draft follow-ups: %+v", followDraft)
	}
	followSim := BuildSuggestedPrompts([]string{"simulate_purchase"}, 0)
	if len(followSim) != 2 || followSim[0] != "Coba skenario lain" {
		t.Fatalf("unexpected simulate follow-ups: %+v", followSim)
	}
	if got := BuildSuggestedPrompts([]string{"list_accounts"}, 0); got != nil {
		t.Fatalf("expected nil for unrelated tool, got %+v", got)
	}
	multi := BuildSuggestedPrompts([]string{"get_spending_trend", "get_spending_trend", "forecast_month_end"}, 0)
	if len(multi) > 3 {
		t.Fatalf("expected max 3, got %+v", multi)
	}
	seen = map[string]bool{}
	for _, p := range multi {
		if seen[p] {
			t.Fatalf("duplicate follow-up: %q", p)
		}
		seen[p] = true
	}
}

func TestAnalyticsToolsRegisteredAndNoWriteTools(t *testing.T) {
	required := map[string]bool{
		"compare_periods":            false,
		"get_spending_trend":         false,
		"forecast_month_end":         false,
		"get_category_daily_average": false,
		"get_financial_summary":      false,
		"get_category_breakdown":     false,
		"search_transactions":        false,
		"list_groups":                false,
		"list_accounts":              false,
		"list_categories":            false,
		"propose_transaction":        false,
		"propose_transfer":           false,
		"simulate_purchase":          false,
	}
	for _, tool := range AssistantToolDefinitions() {
		name := strings.ToLower(tool.Function.Name)
		if _, ok := required[tool.Function.Name]; ok {
			required[tool.Function.Name] = true
		}
		if strings.Contains(name, "delete") || strings.Contains(name, "edit") || strings.Contains(name, "update") {
			t.Fatalf("forbidden mutating tool exposed: %s", tool.Function.Name)
		}
	}
	for name, found := range required {
		if !found {
			t.Fatalf("required tool missing: %s", name)
		}
	}
}

func TestSearchTransactionsSchemaHasSortAndAmountFilters(t *testing.T) {
	var params map[string]any
	for _, tool := range AssistantToolDefinitions() {
		if tool.Function.Name == "search_transactions" {
			params = tool.Function.Parameters
			break
		}
	}
	if params == nil {
		t.Fatal("search_transactions tool not found")
	}
	props := params["properties"].(map[string]any)
	for _, key := range []string{"sort_by", "min_amount", "max_amount"} {
		if _, ok := props[key]; !ok {
			t.Fatalf("search_transactions missing property %s", key)
		}
	}
}

func TestServiceSuggestionsFallback(t *testing.T) {
	svc := NewService(&fakeLLMClient{}, &fakeExecutor{}, NewRateLimiter(10), 2048)
	prompts, err := svc.Suggestions(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prompts) != 2 || prompts[0] != "Apa yang bisa Nata bantu?" {
		t.Fatalf("unexpected fallback suggestions: %+v", prompts)
	}
}

func TestServiceFillsSuggestedPromptsFromUsedTools(t *testing.T) {
	userID := uuid.New()
	llm := &fakeLLMClient{
		responses: []CompletionResult{
			{ToolCalls: []ToolCall{{
				ID:   "call_compare",
				Type: "function",
				Function: ToolCallFunction{
					Name:      "compare_periods",
					Arguments: `{"scope":"personal"}`,
				},
			}}},
			{Content: "Pengeluaran naik 42,2 persen. [[emotion:balanced]]"},
		},
	}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)
	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "bulan ini dibanding bulan lalu gimana?"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.SuggestedPrompts) == 0 || res.SuggestedPrompts[0] != "Lihat tren beberapa periode" {
		t.Fatalf("unexpected suggested prompts: %+v", res.SuggestedPrompts)
	}
}

func TestBuildSystemPromptMentionsAnalyticsRules(t *testing.T) {
	prompt := BuildSystemPrompt(time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC), map[string]any{"period": map[string]any{}})
	for _, snippet := range []string{
		"compare_periods",
		"get_spending_trend",
		"forecast_month_end",
		"get_category_daily_average",
		"simulate_purchase",
		"JANGAN menebak harga",
		"JANGAN menyebut kisaran harga dari pengetahuan umum",
		"TIDAK BOLEH menebak kategori",
		"sort_by amount_desc",
		"Gaya menjawab yang natural",
		"Jangan selalu menutup dengan pertanyaan",
		"jangan otomatis memilih balanced",
		"Ekspresikan emosi itu juga lewat pilihan kata",
		"maksimal sekali dalam satu balasan",
		"Jangan memanggil nama depannya di setiap balasan",
		"default-nya pakai \"kamu\"",
	} {
		if !strings.Contains(prompt, snippet) {
			t.Fatalf("system prompt missing %q", snippet)
		}
	}
}
