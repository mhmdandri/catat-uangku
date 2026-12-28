package assistant

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/dashboard"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeLLMClient struct {
	responses []CompletionResult
	calls     int
}

func (f *fakeLLMClient) Complete(_ context.Context, _ CompletionRequest) (CompletionResult, error) {
	if f.calls >= len(f.responses) {
		return CompletionResult{Content: "Selesai."}, nil
	}
	r := f.responses[f.calls]
	f.calls++
	return r, nil
}

type fakeExecutor struct {
	lastTool string
	draft    *TransactionDraftAction
}

func (e *fakeExecutor) InitialSnapshot(_ context.Context, _ uuid.UUID) map[string]any {
	return map[string]any{"account_count": 1}
}

func (e *fakeExecutor) Execute(_ context.Context, _ uuid.UUID, call ToolCall) (string, *TransactionDraftAction, error) {
	e.lastTool = call.Function.Name
	if call.Function.Name == "propose_transaction" {
		return `{"status":"draft_ready"}`, e.draft, nil
	}
	return `{"ok":true}`, nil, nil
}

func TestToolCallingProposeTransaction(t *testing.T) {
	userID := uuid.New()
	draft := &TransactionDraftAction{
		Type:        "create_transaction",
		TxType:      "expense",
		Title:       "Parkir Motor",
		Amount:      5000,
		AccountID:   nil,
		Description: "Di stasiun gambir",
		Date:        "2026-12-28",
	}

	llm := &fakeLLMClient{
		responses: []CompletionResult{
			{
				ToolCalls: []ToolCall{
					{
						ID:   "call_1",
						Type: "function",
						Function: ToolCallFunction{
							Name:      "propose_transaction",
							Arguments: `{"tx_type":"expense","title":"Parkir Motor","amount":5000,"description":"Di stasiun gambir"}`,
						},
					},
				},
			},
			{
				Content: "Siap, Nata sudah siapkan drafnya ya. Tinggal pilih rekening lalu tekan Setujui & Simpan.",
			},
		},
	}

	exec := &fakeExecutor{draft: draft}
	svc := NewService(llm, exec, NewRateLimiter(10), 2048)

	res, err := svc.Chat(context.Background(), userID, ChatRequest{
		Message: "catat parkir motor 5000 di stasiun gambir",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if exec.lastTool != "propose_transaction" {
		t.Fatalf("expected propose_transaction tool call, got %q", exec.lastTool)
	}
	if res.Action == nil || res.Action.Title != "Parkir Motor" || res.Action.AccountID != nil {
		t.Fatalf("unexpected draft action: %+v", res.Action)
	}
	if len(res.UsedTools) != 1 || res.UsedTools[0] != "propose_transaction" {
		t.Fatalf("unexpected used tools: %+v", res.UsedTools)
	}
}

func TestStructuredFallbackBlocksNonCreateAction(t *testing.T) {
	raw := "```json\n{\"reply\":\"Nata tidak bisa hapus transaksi ya.\",\"action\":{\"type\":\"delete_transaction\",\"title\":\"X\"}}\n```"
	reply, action := parseStructuredFallback(raw)
	if reply != "Nata tidak bisa hapus transaksi ya." {
		t.Fatalf("unexpected reply: %q", reply)
	}
	if action != nil {
		t.Fatalf("expected nil action for delete_transaction, got %+v", action)
	}
}

func TestRateLimiter(t *testing.T) {
	userID := uuid.New()
	limiter := NewRateLimiter(2)
	now := time.Now()
	if !limiter.allowAt(userID, now) || !limiter.allowAt(userID, now.Add(time.Second)) {
		t.Fatal("expected first two requests to pass")
	}
	if limiter.allowAt(userID, now.Add(2*time.Second)) {
		t.Fatal("expected third request within a minute to be rate limited")
	}
	if !limiter.allowAt(userID, now.Add(61*time.Second)) {
		t.Fatal("expected request after window reset to pass")
	}
}

func TestServiceRateLimitError(t *testing.T) {
	userID := uuid.New()
	llm := &fakeLLMClient{responses: []CompletionResult{{Content: "Halo"}}}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(1), 2048)

	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "halo"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "halo lagi"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}
}

func TestMaxToolStepsTermination(t *testing.T) {
	userID := uuid.New()
	tc := ToolCall{ID: "loop", Type: "function", Function: ToolCallFunction{Name: "list_accounts", Arguments: "{}"}}
	llm := &fakeLLMClient{
		responses: []CompletionResult{
			{ToolCalls: []ToolCall{tc}},
			{ToolCalls: []ToolCall{tc}},
			{ToolCalls: []ToolCall{tc}},
			{ToolCalls: []ToolCall{tc}},
			{Content: "Ini ringkasan akhirnya ya."},
		},
	}
	svc := NewService(llm, &fakeExecutor{}, NewRateLimiter(10), 2048)
	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "cek semua rekening"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Reply != "Ini ringkasan akhirnya ya." {
		t.Fatalf("unexpected reply: %q", res.Reply)
	}
}

func TestNoDeleteToolExposed(t *testing.T) {
	for _, tool := range AssistantToolDefinitions() {
		if tool.Function.Name == "delete_transaction" || tool.Function.Name == "delete_account" {
			t.Fatalf("forbidden delete tool exposed: %s", tool.Function.Name)
		}
	}
}

func TestParseSSEResponse(t *testing.T) {
	body := `data: {"choices":[{"delta":{"role":"assistant","content":"Halo "}}]}

data: {"choices":[{"delta":{"content":"Thoriq!"}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"list_","arguments":"{\"t"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"accounts","arguments":"ype\":\"all\"}"}}]}}]}

data: [DONE]`

	res, err := parseSSEResponse(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Content != "Halo Thoriq!" {
		t.Fatalf("unexpected content: %q", res.Content)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Function.Name != "list_accounts" || res.ToolCalls[0].Function.Arguments != `{"type":"all"}` {
		t.Fatalf("unexpected tool calls: %+v", res.ToolCalls)
	}
}

func TestComputeFinancialRatios(t *testing.T) {
	summary := dashboard.DashboardSummaryResponse{
		AccountsSummary: []accounts.AccountSummaryResponse{
			{Currency: "IDR", TotalBalance: 30000000},
		},
		CurrentMonth: dashboard.CurrentMonthSummary{
			TotalIncome:  10000000,
			TotalExpense: 4000000,
		},
		MonthlyCashflow: []dashboard.MonthlyCashflowPoint{
			{Expense: 5000000},
			{Expense: 7000000},
		},
	}

	r := computeFinancialRatios(summary)
	if r["expense_ratio_pct"] != 40.0 {
		t.Fatalf("expected expense_ratio_pct 40.0, got %v", r["expense_ratio_pct"])
	}
	if r["savings_rate_pct"] != 60.0 {
		t.Fatalf("expected savings_rate_pct 60.0, got %v", r["savings_rate_pct"])
	}
	if r["avg_monthly_expense"] != 6000000.0 {
		t.Fatalf("expected avg_monthly_expense 6000000.0, got %v", r["avg_monthly_expense"])
	}
	if r["emergency_fund_months"] != 5.0 {
		t.Fatalf("expected emergency_fund_months 5.0, got %v", r["emergency_fund_months"])
	}

	// Zero income edge case must return nil ratios, never Inf/NaN
	zeroIncome := computeFinancialRatios(dashboard.DashboardSummaryResponse{})
	if zeroIncome["expense_ratio_pct"] != nil || zeroIncome["savings_rate_pct"] != nil {
		t.Fatalf("expected nil ratios when income is 0, got %+v", zeroIncome)
	}
}

func TestExtractEmotionAndClean(t *testing.T) {
	reply, emotion := extractEmotionAndClean("Gak usah sedih ya, Nata temani evaluasi pelan-pelan. <i>Semangat!</i>\n[[emotion:empathetic]]")
	if emotion != "empathetic" {
		t.Fatalf("expected empathetic, got %q", emotion)
	}
	if reply != "Gak usah sedih ya, Nata temani evaluasi pelan-pelan. Semangat!" {
		t.Fatalf("unexpected cleaned reply: %q", reply)
	}

	reply2, emotion2 := extractEmotionAndClean("Pengeluaran aman kok. [[emotion:invalid_mood]]")
	if emotion2 != "balanced" {
		t.Fatalf("expected fallback balanced, got %q", emotion2)
	}
	if reply2 != "Pengeluaran aman kok." {
		t.Fatalf("unexpected cleaned reply2: %q", reply2)
	}
}

func TestDetectQuickLink(t *testing.T) {
	if link := detectQuickLink("hapus transaksi tadi dong"); link == nil || link.Href != "/dashboard/transactions" {
		t.Fatalf("expected transactions quick link, got %+v", link)
	}
	if link := detectQuickLink("tolong delete rekening BCA"); link == nil || link.Href != "/dashboard/accounts" {
		t.Fatalf("expected accounts quick link, got %+v", link)
	}
	if link := detectQuickLink("cek saldo rekening saya"); link != nil {
		t.Fatalf("expected nil quick link, got %+v", link)
	}
}
