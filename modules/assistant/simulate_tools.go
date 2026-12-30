package assistant

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/dashboard"
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

func SimulationToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Type: "function",
			Function: ToolFunctionSchema{
				Name:        "simulate_purchase",
				Description: "Mensimulasikan kemampuan membeli barang secara cash atau cicilan berdasarkan rata-rata pemasukan/pengeluaran dan saldo rekening pengguna. Tidak menyimpan data apa pun. HANYA panggil jika pengguna sudah menyebutkan harga barang secara jelas; JANGAN menebak atau mengasumsikan harga sendiri. Jika harga belum disebut, tanyakan dulu ke pengguna.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"item": map[string]any{
							"type":        "string",
							"description": "Nama barang/keperluan yang disimulasikan (opsional).",
						},
						"price": map[string]any{
							"type":        "number",
							"description": "Harga barang dalam Rupiah (harus lebih besar dari 0).",
						},
						"payment_type": map[string]any{
							"type":        "string",
							"enum":        []string{"cash", "installment"},
							"description": "cash untuk bayar penuh di depan; installment untuk cicilan.",
						},
						"down_payment": map[string]any{
							"type":        "number",
							"description": "Uang muka untuk cicilan (opsional, default 0).",
						},
						"tenor_months": map[string]any{
							"type":        "integer",
							"description": "Lama cicilan dalam bulan (wajib untuk installment, 1 sampai 60).",
							"minimum":     1,
							"maximum":     60,
						},
						"annual_interest_rate_percent": map[string]any{
							"type":        "number",
							"description": "Bunga tahunan dalam persen (opsional, default 0; dihitung flat).",
						},
					},
					"required": []string{"price", "payment_type"},
				},
			},
		},
	}
}

var (
	priceUnitRe      = regexp.MustCompile(`(?i)(juta|ribu|rupiah|\brp\b|\d\s*(?:jt|rb)\b)`)
	pricePrefixedRe  = regexp.MustCompile(`(?i)(harga|seharga|biaya|budget|anggaran|dana)\s*(?:rp\.?\s*)?\d+`)
	numberTokenRe    = regexp.MustCompile(`\d[\d.,]*`)
	digitOnlyStripRe = regexp.MustCompile(`\D`)
)

func textMentionsPrice(text string) bool {
	if priceUnitRe.MatchString(text) || pricePrefixedRe.MatchString(text) {
		return true
	}
	for _, token := range numberTokenRe.FindAllString(text, -1) {
		digits := digitOnlyStripRe.ReplaceAllString(token, "")
		if len(digits) >= 4 {
			return true
		}
	}
	return false
}

// conversationMentionsPrice ensures the user has actually mentioned a price
// (current message or user history) before simulate_purchase is executed.
func conversationMentionsPrice(message string, history []ChatHistoryMessage) bool {
	if textMentionsPrice(message) {
		return true
	}
	for i := len(history) - 1; i >= 0; i-- {
		if strings.ToLower(strings.TrimSpace(history[i].Role)) == "user" && textMentionsPrice(history[i].Content) {
			return true
		}
	}
	return false
}

type purchaseSimulationInput struct {
	Item               string
	Price              float64
	PaymentType        string
	DownPayment        float64
	TenorMonths        int
	AnnualInterestRate float64
}

type financeSnapshot struct {
	AvgMonthlyIncome  float64
	AvgMonthlyExpense float64
	PeriodsUsed       int
	Balance           float64
	Currency          string
}

func buildFinanceSnapshot(summary dashboard.DashboardSummaryResponse) financeSnapshot {
	income, expense, periods := averageCompletedMonthlyTotals(summary)
	balance, currency := primaryAccountBalance(summary.AccountsSummary)
	return financeSnapshot{
		AvgMonthlyIncome:  income,
		AvgMonthlyExpense: expense,
		PeriodsUsed:       periods,
		Balance:           balance,
		Currency:          currency,
	}
}

func averageCompletedMonthlyTotals(summary dashboard.DashboardSummaryResponse) (float64, float64, int) {
	points := summary.MonthlyCashflow
	if len(points) > 1 {
		var incomeSum, expenseSum float64
		used := 0
		for _, p := range points[:len(points)-1] {
			if p.Income == 0 && p.Expense == 0 {
				continue
			}
			incomeSum += p.Income
			expenseSum += p.Expense
			used++
		}
		if used > 0 {
			return incomeSum / float64(used), expenseSum / float64(used), used
		}
	}
	if summary.CurrentMonth.TotalIncome > 0 || summary.CurrentMonth.TotalExpense > 0 {
		return summary.CurrentMonth.TotalIncome, summary.CurrentMonth.TotalExpense, 1
	}
	return 0, 0, 0
}

func primaryAccountBalance(items []accounts.AccountSummaryResponse) (float64, string) {
	if len(items) == 0 {
		return 0, "IDR"
	}
	for _, item := range items {
		if strings.EqualFold(item.Currency, "IDR") {
			return item.TotalBalance, item.Currency
		}
	}
	return items[0].TotalBalance, items[0].Currency
}

func normalizePaymentType(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "cash", "tunai":
		return "cash", nil
	case "installment", "cicilan", "kredit":
		return "installment", nil
	default:
		return "", errors.New("payment_type harus cash atau installment")
	}
}

func simulatePurchaseFromSnapshot(snapshot financeSnapshot, input purchaseSimulationInput) map[string]any {
	paymentType := input.PaymentType
	if paymentType == "" {
		paymentType = "cash"
	}
	price := input.Price
	downPayment := input.DownPayment
	tenor := input.TenorMonths
	rate := input.AnnualInterestRate

	principalFinanced := 0.0
	totalInterest := 0.0
	totalPayment := price
	monthlyInstallment := 0.0
	balanceAfterImmediate := snapshot.Balance - price

	if paymentType == "installment" {
		principalFinanced = price - downPayment
		if principalFinanced < 0 {
			principalFinanced = 0
		}
		totalInterest = principalFinanced * (rate / 100) * (float64(tenor) / 12)
		if totalInterest < 0 {
			totalInterest = 0
		}
		totalPayment = price + totalInterest
		if tenor > 0 {
			monthlyInstallment = (principalFinanced + totalInterest) / float64(tenor)
		}
		balanceAfterImmediate = snapshot.Balance - downPayment
	}

	monthlySurplusBefore := snapshot.AvgMonthlyIncome - snapshot.AvgMonthlyExpense
	monthlySurplusAfter := monthlySurplusBefore - monthlyInstallment
	if paymentType == "cash" {
		monthlySurplusAfter = monthlySurplusBefore
	}

	var installmentToIncomePct any = nil
	if paymentType == "installment" && snapshot.AvgMonthlyIncome > 0 {
		installmentToIncomePct = roundOneDecimal((monthlyInstallment / snapshot.AvgMonthlyIncome) * 100)
	}
	var emergencyFundMonthsAfter any = nil
	if snapshot.AvgMonthlyExpense > 0 {
		months := balanceAfterImmediate / snapshot.AvgMonthlyExpense
		if months < 0 {
			months = 0
		}
		emergencyFundMonthsAfter = roundOneDecimal(months)
	}

	assessment := assessPurchase(paymentType, snapshot, balanceAfterImmediate, monthlySurplusAfter, installmentToIncomePct)
	assumptions := make([]string, 0, 3)
	if paymentType == "installment" {
		assumptions = append(assumptions, "Bunga dihitung flat dari pokok pembiayaan (harga dikurangi uang muka).")
		assumptions = append(assumptions, "Belum termasuk biaya admin, asuransi, provisi, atau denda.")
	} else {
		assumptions = append(assumptions, "Pembelian cash langsung mengurangi saldo rekening sebesar harga barang.")
	}
	if snapshot.PeriodsUsed > 0 {
		assumptions = append(assumptions, "Rata-rata pemasukan dan pengeluaran dihitung dari periode selesai yang tersedia; saldo memakai ringkasan rekening saat ini.")
	} else {
		assumptions = append(assumptions, "Belum ada riwayat pemasukan/pengeluaran yang cukup; simulasi hanya memakai saldo rekening saat ini.")
	}

	tenorValue := any(nil)
	if paymentType == "installment" {
		tenorValue = tenor
	}
	result := map[string]any{
		"item":                         strings.TrimSpace(input.Item),
		"payment_type":                 paymentType,
		"price":                        roundOneDecimal(price),
		"down_payment":                 roundOneDecimal(downPayment),
		"tenor_months":                 tenorValue,
		"annual_interest_rate_percent": rate,
		"interest_method":              nil,
		"principal_financed":           roundOneDecimal(principalFinanced),
		"total_interest":               roundOneDecimal(totalInterest),
		"total_payment":                roundOneDecimal(totalPayment),
		"monthly_installment":          roundOneDecimal(monthlyInstallment),
		"balance_before":               roundOneDecimal(snapshot.Balance),
		"balance_after_immediate":      roundOneDecimal(balanceAfterImmediate),
		"average_monthly_income":       roundOneDecimal(snapshot.AvgMonthlyIncome),
		"average_monthly_expense":      roundOneDecimal(snapshot.AvgMonthlyExpense),
		"monthly_surplus_before":       roundOneDecimal(monthlySurplusBefore),
		"monthly_surplus_after":        roundOneDecimal(monthlySurplusAfter),
		"installment_to_income_pct":    installmentToIncomePct,
		"emergency_fund_months_after":  emergencyFundMonthsAfter,
		"assessment":                   assessment,
		"history_periods_used":         snapshot.PeriodsUsed,
		"currency":                     snapshot.Currency,
		"assumptions":                  assumptions,
	}
	if paymentType == "installment" {
		result["interest_method"] = "flat"
	}
	return result
}

func assessPurchase(
	paymentType string,
	snapshot financeSnapshot,
	balanceAfterImmediate float64,
	monthlySurplusAfter float64,
	installmentToIncomePct any,
) string {
	if snapshot.Balance <= 0 && snapshot.PeriodsUsed == 0 {
		return "data_belum_cukup"
	}
	if paymentType == "installment" && snapshot.PeriodsUsed == 0 {
		return "data_belum_cukup"
	}
	if balanceAfterImmediate < 0 {
		return "belum_disarankan"
	}
	if paymentType == "installment" {
		if snapshot.PeriodsUsed > 0 && snapshot.AvgMonthlyIncome > 0 && monthlySurplusAfter < 0 {
			return "belum_disarankan"
		}
		if pct, ok := installmentToIncomePct.(float64); ok && pct > 30 {
			return "perlu_hati_hati"
		}
		if snapshot.AvgMonthlyExpense > 0 && monthlySurplusAfter < 0 {
			return "belum_disarankan"
		}
		if snapshot.AvgMonthlyExpense > 0 && balanceAfterImmediate < snapshot.AvgMonthlyExpense {
			return "perlu_hati_hati"
		}
		return "aman"
	}
	if snapshot.AvgMonthlyExpense > 0 && balanceAfterImmediate < 3*snapshot.AvgMonthlyExpense {
		return "perlu_hati_hati"
	}
	return "aman"
}

func (e *DBToolExecutor) simulatePurchase(ctx context.Context, userID uuid.UUID, rawArgs string) (map[string]any, error) {
	var args struct {
		Item               string  `json:"item"`
		Price              float64 `json:"price"`
		PaymentType        string  `json:"payment_type"`
		DownPayment        float64 `json:"down_payment"`
		TenorMonths        int     `json:"tenor_months"`
		AnnualInterestRate float64 `json:"annual_interest_rate_percent"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return map[string]any{"error": "argumen simulate_purchase tidak valid"}, nil
	}
	if math.IsNaN(args.Price) || math.IsInf(args.Price, 0) || args.Price <= 0 {
		return map[string]any{"error": "harga barang belum disebutkan atau tidak valid. Jangan menebak harga; tanyakan harga ke pengguna terlebih dahulu."}, nil
	}
	paymentType, err := normalizePaymentType(args.PaymentType)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	if math.IsNaN(args.DownPayment) || math.IsInf(args.DownPayment, 0) || args.DownPayment < 0 {
		return map[string]any{"error": "down_payment tidak boleh negatif"}, nil
	}
	if paymentType == "installment" {
		if args.TenorMonths <= 0 || args.TenorMonths > 60 {
			return map[string]any{"error": "tenor_months wajib diisi antara 1 sampai 60 bulan untuk pembelian cicilan"}, nil
		}
		if args.DownPayment > args.Price {
			return map[string]any{"error": "down_payment tidak boleh melebihi harga"}, nil
		}
	} else {
		args.DownPayment = 0
		args.TenorMonths = 0
	}
	if math.IsNaN(args.AnnualInterestRate) || math.IsInf(args.AnnualInterestRate, 0) || args.AnnualInterestRate < 0 {
		return map[string]any{"error": "annual_interest_rate_percent tidak boleh negatif"}, nil
	}

	summary, summaryErr := e.dashboardService.GetSummary(userID, 3)
	if summaryErr != nil {
		return map[string]any{"error": "gagal mengambil ringkasan keuangan untuk simulasi"}, nil
	}
	snapshot := buildFinanceSnapshot(summary)
	input := purchaseSimulationInput{
		Item:               args.Item,
		Price:              args.Price,
		PaymentType:        paymentType,
		DownPayment:        args.DownPayment,
		TenorMonths:        args.TenorMonths,
		AnnualInterestRate: args.AnnualInterestRate,
	}
	return simulatePurchaseFromSnapshot(snapshot, input), nil
}
