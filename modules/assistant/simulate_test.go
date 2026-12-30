package assistant

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func testFinanceSnapshot(income, expense, balance float64, periods int) financeSnapshot {
	return financeSnapshot{
		AvgMonthlyIncome:  income,
		AvgMonthlyExpense: expense,
		PeriodsUsed:       periods,
		Balance:           balance,
		Currency:          "IDR",
	}
}

func TestSimulatePurchaseCashAssessment(t *testing.T) {
	input := purchaseSimulationInput{Item: "HP", Price: 5000000, PaymentType: "cash"}

	safe := simulatePurchaseFromSnapshot(testFinanceSnapshot(8500000, 4000000, 20000000, 2), input)
	if safe["assessment"] != "aman" {
		t.Fatalf("expected aman, got %v", safe["assessment"])
	}
	if !almostEqual(safe["total_payment"].(float64), 5000000) || !almostEqual(safe["balance_after_immediate"].(float64), 15000000) {
		t.Fatalf("unexpected cash simulation: %+v", safe)
	}
	if !almostEqual(safe["monthly_installment"].(float64), 0) {
		t.Fatalf("cash monthly_installment should be 0, got %v", safe["monthly_installment"])
	}
	if safe["tenor_months"] != nil || safe["interest_method"] != nil {
		t.Fatalf("cash should not expose installment fields: %+v", safe)
	}

	caution := simulatePurchaseFromSnapshot(testFinanceSnapshot(8500000, 4000000, 8000000, 2), input)
	if caution["assessment"] != "perlu_hati_hati" {
		t.Fatalf("expected perlu_hati_hati, got %v", caution["assessment"])
	}

	notRecommended := simulatePurchaseFromSnapshot(testFinanceSnapshot(8500000, 4000000, 4000000, 2), input)
	if notRecommended["assessment"] != "belum_disarankan" {
		t.Fatalf("expected belum_disarankan, got %v", notRecommended["assessment"])
	}

	noData := simulatePurchaseFromSnapshot(testFinanceSnapshot(0, 0, 0, 0), input)
	if noData["assessment"] != "data_belum_cukup" {
		t.Fatalf("expected data_belum_cukup, got %v", noData["assessment"])
	}
}

func TestSimulatePurchaseInstallmentCalculation(t *testing.T) {
	snapshot := testFinanceSnapshot(8500000, 4000000, 20000000, 2)

	zeroInterest := simulatePurchaseFromSnapshot(snapshot, purchaseSimulationInput{
		Item: "Laptop", Price: 5000000, PaymentType: "installment", TenorMonths: 12,
	})
	if !almostEqual(zeroInterest["monthly_installment"].(float64), 416666.7) {
		t.Fatalf("expected monthly 416666.7, got %v", zeroInterest["monthly_installment"])
	}
	if !almostEqual(zeroInterest["total_interest"].(float64), 0) || !almostEqual(zeroInterest["total_payment"].(float64), 5000000) {
		t.Fatalf("unexpected zero-interest totals: %+v", zeroInterest)
	}
	if zeroInterest["interest_method"] != "flat" {
		t.Fatalf("expected flat interest method, got %v", zeroInterest["interest_method"])
	}
	if zeroInterest["assessment"] != "aman" {
		t.Fatalf("expected aman, got %v", zeroInterest["assessment"])
	}

	withInterest := simulatePurchaseFromSnapshot(snapshot, purchaseSimulationInput{
		Item: "Laptop", Price: 5000000, PaymentType: "installment", TenorMonths: 12, AnnualInterestRate: 12,
	})
	if !almostEqual(withInterest["total_interest"].(float64), 600000) {
		t.Fatalf("expected flat interest 600000, got %v", withInterest["total_interest"])
	}
	if !almostEqual(withInterest["total_payment"].(float64), 5600000) {
		t.Fatalf("expected total payment 5600000, got %v", withInterest["total_payment"])
	}
	if !almostEqual(withInterest["monthly_installment"].(float64), 466666.7) {
		t.Fatalf("expected monthly 466666.7, got %v", withInterest["monthly_installment"])
	}

	withDownPayment := simulatePurchaseFromSnapshot(snapshot, purchaseSimulationInput{
		Item: "Motor", Price: 6000000, PaymentType: "installment", DownPayment: 1000000, TenorMonths: 12,
	})
	if !almostEqual(withDownPayment["principal_financed"].(float64), 5000000) {
		t.Fatalf("expected principal 5000000, got %v", withDownPayment["principal_financed"])
	}
	if !almostEqual(withDownPayment["monthly_installment"].(float64), 416666.7) {
		t.Fatalf("expected monthly 416666.7, got %v", withDownPayment["monthly_installment"])
	}
	if !almostEqual(withDownPayment["balance_after_immediate"].(float64), 19000000) {
		t.Fatalf("expected balance after DP 19000000, got %v", withDownPayment["balance_after_immediate"])
	}
	if !almostEqual(withDownPayment["total_payment"].(float64), 6000000) {
		t.Fatalf("expected total payment 6000000, got %v", withDownPayment["total_payment"])
	}
}

func TestSimulatePurchaseInstallmentAssessment(t *testing.T) {
	highRatio := simulatePurchaseFromSnapshot(testFinanceSnapshot(2000000, 1000000, 10000000, 2), purchaseSimulationInput{
		Price: 8000000, PaymentType: "installment", TenorMonths: 12,
	})
	if highRatio["assessment"] != "perlu_hati_hati" {
		t.Fatalf("expected perlu_hati_hati for ratio > 30%%, got %v (pct=%v)", highRatio["assessment"], highRatio["installment_to_income_pct"])
	}

	negativeSurplus := simulatePurchaseFromSnapshot(testFinanceSnapshot(2000000, 2500000, 10000000, 2), purchaseSimulationInput{
		Price: 1000000, PaymentType: "installment", TenorMonths: 12,
	})
	if negativeSurplus["assessment"] != "belum_disarankan" {
		t.Fatalf("expected belum_disarankan for negative surplus, got %v", negativeSurplus["assessment"])
	}

	noHistory := simulatePurchaseFromSnapshot(testFinanceSnapshot(0, 0, 10000000, 0), purchaseSimulationInput{
		Price: 1000000, PaymentType: "installment", TenorMonths: 12,
	})
	if noHistory["assessment"] != "data_belum_cukup" {
		t.Fatalf("expected data_belum_cukup for installment without history, got %v", noHistory["assessment"])
	}

	noIncome := simulatePurchaseFromSnapshot(testFinanceSnapshot(0, 500000, 10000000, 2), purchaseSimulationInput{
		Price: 1000000, PaymentType: "installment", TenorMonths: 12,
	})
	if noIncome["installment_to_income_pct"] != nil {
		t.Fatalf("expected nil installment_to_income_pct when income is 0, got %v", noIncome["installment_to_income_pct"])
	}
}

func TestSimulatePurchaseValidation(t *testing.T) {
	exec := &DBToolExecutor{}
	userID := uuid.New()
	cases := []string{
		`{"price":0,"payment_type":"cash"}`,
		`{"price":1000000,"payment_type":"lainnya"}`,
		`{"price":1000000,"payment_type":"installment"}`,
		`{"price":1000000,"payment_type":"installment","tenor_months":12,"down_payment":2000000}`,
		`{"price":1000000,"payment_type":"installment","tenor_months":12,"annual_interest_rate_percent":-1}`,
	}
	for _, raw := range cases {
		res, err := exec.simulatePurchase(context.Background(), userID, raw)
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", raw, err)
		}
		if _, ok := res["error"]; !ok {
			t.Fatalf("expected validation error for %s, got %+v", raw, res)
		}
	}
	if mt, err := normalizePaymentType(" Cicilan "); err != nil || mt != "installment" {
		t.Fatalf("expected Cicilan -> installment, got %q err=%v", mt, err)
	}
}

func TestConversationMentionsPrice(t *testing.T) {
	if conversationMentionsPrice("kalau aku beli motor honda beat besok aman ga ya?", nil) {
		t.Fatal("question without price must not be considered mentioning price")
	}
	for _, msg := range []string{"harganya 18 juta", "Rp 18.000.000 cash", "dua puluh juta", "budget 20jt", "15rb aja"} {
		if !conversationMentionsPrice(msg, nil) {
			t.Fatalf("expected price mention detected in %q", msg)
		}
	}
	history := []ChatHistoryMessage{
		{Role: "assistant", Content: "Harganya sekitar 20 juta ya"},
		{Role: "user", Content: "harganya 18 juta"},
	}
	if !conversationMentionsPrice("kalau cicil 12 bulan?", history) {
		t.Fatal("expected price mention from user history to be detected")
	}
	assistantOnly := []ChatHistoryMessage{{Role: "assistant", Content: "harga 20 juta"}}
	if conversationMentionsPrice("kalau cicil 12 bulan?", assistantOnly) {
		t.Fatal("price only in assistant history must not count")
	}
}

func TestServiceGuardsSimulatePurchaseWithoutPrice(t *testing.T) {
	userID := uuid.New()
	call := ToolCall{
		ID:   "call_sim",
		Type: "function",
		Function: ToolCallFunction{
			Name:      "simulate_purchase",
			Arguments: `{"item":"Motor Honda Beat","price":20000000,"payment_type":"cash"}`,
		},
	}
	llm := &fakeLLMClient{responses: []CompletionResult{
		{ToolCalls: []ToolCall{call}},
		{Content: "Harga motornya kisaran berapa ya? [[emotion:balanced]]"},
	}}
	exec := &fakeExecutor{}
	svc := NewService(llm, exec, NewRateLimiter(10), 2048)
	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "kalau aku beli motor honda beat besok aman ga ya?"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exec.lastTool != "" {
		t.Fatalf("executor must not run simulate_purchase without user price, got %q", exec.lastTool)
	}
	if len(res.UsedTools) != 0 || len(res.QuickLinks) != 0 {
		t.Fatalf("rejected simulate_purchase must not expose tools/quick links: tools=%+v links=%+v", res.UsedTools, res.QuickLinks)
	}

	llmAllowed := &fakeLLMClient{responses: []CompletionResult{
		{ToolCalls: []ToolCall{call}},
		{Content: "Simulasi siap. [[emotion:balanced]]"},
	}}
	execAllowed := &fakeExecutor{}
	svcAllowed := NewService(llmAllowed, execAllowed, NewRateLimiter(10), 2048)
	_, err = svcAllowed.Chat(context.Background(), userID, ChatRequest{Message: "harganya 18 juta cash aman nggak?"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if execAllowed.lastTool != "simulate_purchase" {
		t.Fatalf("expected simulate_purchase to run when user mentions price, got %q", execAllowed.lastTool)
	}
}
