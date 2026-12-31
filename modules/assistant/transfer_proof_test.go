package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestParseTransferProofRealOCR(t *testing.T) {
	cases := []struct {
		file    string
		nominal float64
		fee     float64
		total   float64
		method  string
	}{
		{"mandiri_livin_bifast.txt", 14_600_000, 2_500, 14_602_500, "BI Fast"},
		{"mandiri_livin_lama.txt", 305_000, 6_500, 311_500, "Online"},
		{"gopay_ke_bca.txt", 255_000, 2_500, 257_500, ""},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "ocr_transfer", tc.file))
			if err != nil {
				t.Fatalf("read testdata: %v", err)
			}
			info := ParseTransferProofOCR(string(raw))
			if !info.IsTransferProof {
				t.Fatalf("expected transfer proof, got %+v", info)
			}
			if info.Nominal != tc.nominal {
				t.Errorf("nominal: want %v, got %v", tc.nominal, info.Nominal)
			}
			if info.Fee != tc.fee {
				t.Errorf("fee: want %v, got %v", tc.fee, info.Fee)
			}
			if info.Total != tc.total {
				t.Errorf("total: want %v, got %v", tc.total, info.Total)
			}
			if info.Method != tc.method {
				t.Errorf("method: want %q, got %q", tc.method, info.Method)
			}
		})
	}
}

// Teks OCR struk Livin' by Mandiri: transfer Rp3.000.000 + biaya BI Fast
// Rp2.500, dengan total transaksi Rp3.002.500.
const livinTransferOCR = `[HASIL OCR STRUK]
Livin by mandiri
Transfer Rupiah
Transfer Berhasil!
30 Des 2026 18:46:09 WIB
Penerima
THORIQ NAGHI IRAWAN
Bank Jago - 104719322421
Detail Transaksi
Nominal Transfer Rp 3.000.000
Metode Transfer BI Fast
No. Referensi 20261230BMR11DJAO
1000221791314
Tujuan Transaksi Lainnya
Biaya Transaksi Rp 2.500
Total Transaksi Rp 3.002.500
Rekening Sumber
THORIQ NAGHI IRAWAN
Bank Mandiri - ..........4227
Keterangan Transaksi
Biaya transaksi termasuk PPN (bila ada)
PT Bank Mandiri (Persero) Tbk
Menara Mandiri 1 - Jakarta Selatan
NPWP 0010611739093000`

func TestParseTransferProofLivin(t *testing.T) {
	info := ParseTransferProofOCR(livinTransferOCR)
	if !info.IsTransferProof {
		t.Fatal("expected Livin transfer receipt to be detected as transfer proof")
	}
	if info.Nominal != 3_000_000 {
		t.Fatalf("expected nominal 3000000, got %v", info.Nominal)
	}
	if info.Fee != 2_500 {
		t.Fatalf("expected fee 2500, got %v", info.Fee)
	}
	if info.Total != 3_002_500 {
		t.Fatalf("expected total 3002500, got %v", info.Total)
	}
	if info.Method != "BI Fast" {
		t.Fatalf("expected method BI Fast, got %q", info.Method)
	}
}

func TestParseTransferProofAdjacentLinesAndAdminFee(t *testing.T) {
	ocr := `[HASIL OCR STRUK]
Transfer Berhasil
Nominal Transfer
Rp 500.000
Biaya Admin
Rp 6.500
Metode Transfer
SKN
Total Transaksi
Rp 506.500`
	info := ParseTransferProofOCR(ocr)
	if !info.IsTransferProof {
		t.Fatal("expected transfer proof")
	}
	if info.Nominal != 500_000 || info.Fee != 6_500 || info.Total != 506_500 {
		t.Fatalf("unexpected amounts: %+v", info)
	}
	if info.Method != "SKN" {
		t.Fatalf("expected SKN, got %q", info.Method)
	}
}

func TestParseTransferProofOnlyTotalAndFee(t *testing.T) {
	ocr := "Transfer Berhasil\nTotal Transaksi Rp 102.500\nBiaya Transaksi Rp 2.500"
	info := ParseTransferProofOCR(ocr)
	if !info.IsTransferProof {
		t.Fatal("expected transfer proof")
	}
	if info.Nominal != 100_000 || info.Fee != 2_500 || info.Total != 102_500 {
		t.Fatalf("unexpected amounts: %+v", info)
	}
}

func TestParseTransferProofWithoutFeeAndDecimalComma(t *testing.T) {
	ocr := "Transfer Berhasil\nNominal Transfer Rp 250.000,00\nTotal Transaksi Rp 250.000,00"
	info := ParseTransferProofOCR(ocr)
	if !info.IsTransferProof {
		t.Fatal("expected transfer proof")
	}
	if info.Nominal != 250_000 || info.Fee != 0 || info.Total != 250_000 {
		t.Fatalf("unexpected amounts: %+v", info)
	}
}

func TestParseTransferProofIgnoresShoppingReceipt(t *testing.T) {
	ocr := `INDOMARET SUDIRMAN
Indomie Goreng 2 7.000
Aqua 600ml 4.000
Subtotal 11.000
Biaya Layanan 1.000
Total Belanja 12.000
Transfer BCA 12.000`
	info := ParseTransferProofOCR(ocr)
	if info.IsTransferProof {
		t.Fatalf("shopping receipt must not be treated as transfer proof: %+v", info)
	}
}

type recordingLLMClient struct {
	responses []CompletionResult
	calls     int
	requests  []CompletionRequest
}

func (f *recordingLLMClient) Complete(_ context.Context, req CompletionRequest) (CompletionResult, error) {
	f.requests = append(f.requests, req)
	if f.calls >= len(f.responses) {
		return CompletionResult{Content: "Selesai."}, nil
	}
	r := f.responses[f.calls]
	f.calls++
	return r, nil
}

type seqDraftExecutor struct {
	drafts []*TransactionDraftAction
	calls  int
}

func (e *seqDraftExecutor) InitialSnapshot(_ context.Context, _ uuid.UUID) map[string]any {
	return map[string]any{"account_count": 1}
}

func (e *seqDraftExecutor) Execute(_ context.Context, _ uuid.UUID, _ ToolCall) (string, *TransactionDraftAction, error) {
	var d *TransactionDraftAction
	if e.calls < len(e.drafts) {
		d = e.drafts[e.calls]
	}
	e.calls++
	return `{"status":"draft_ready"}`, d, nil
}

func strPtr(s string) *string { return &s }

func TestChatTransferProofCorrectsTotalAndAddsFeeDraft(t *testing.T) {
	userID := uuid.New()
	fromID := uuid.New().String()
	toID := uuid.New().String()

	wrongTransfer := &TransactionDraftAction{
		Type:          "create_transfer",
		Title:         "Transfer ke Bank Jago",
		Amount:        3_002_500,
		FromAccountID: strPtr(fromID),
		ToAccountID:   strPtr(toID),
		Date:          "2026-12-30",
	}
	llm := &recordingLLMClient{
		responses: []CompletionResult{
			{ToolCalls: []ToolCall{{
				ID:   "call_1",
				Type: "function",
				Function: ToolCallFunction{
					Name:      "propose_transfer",
					Arguments: `{"from_account_id":"` + fromID + `","to_account_id":"` + toID + `","title":"Transfer ke Bank Jago","amount":3002500}`,
				},
			}}},
			{Content: "Siap, draf transfernya sudah Nata siapkan ya. [[emotion:happy]]"},
		},
	}
	exec := &seqDraftExecutor{drafts: []*TransactionDraftAction{wrongTransfer}}
	svc := NewService(llm, exec, NewRateLimiter(10), 2048)

	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: livinTransferOCR})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Actions) != 2 {
		t.Fatalf("expected 2 drafts (transfer + fee), got %d: %+v", len(res.Actions), res.Actions)
	}
	transfer := res.Actions[0]
	if transfer.Type != "create_transfer" || transfer.Amount != 3_000_000 {
		t.Fatalf("expected transfer Rp3.000.000, got %+v", transfer)
	}
	fee := res.Actions[1]
	if fee.Type != "create_transaction" || fee.TxType != "expense" {
		t.Fatalf("expected expense draft for fee, got %+v", fee)
	}
	if fee.Amount != 2_500 {
		t.Fatalf("expected fee Rp2.500, got %v", fee.Amount)
	}
	if fee.Title != "Biaya Transfer BI Fast" {
		t.Fatalf("unexpected fee title: %q", fee.Title)
	}
	if fee.AccountID == nil || *fee.AccountID != fromID {
		t.Fatalf("expected fee draft to use source account %q, got %v", fromID, fee.AccountID)
	}
	if fee.Date != "2026-12-30" {
		t.Fatalf("expected fee draft date to follow transfer date, got %q", fee.Date)
	}
	if res.Action == nil || res.Action.Amount != 3_000_000 {
		t.Fatalf("primary action should be corrected transfer, got %+v", res.Action)
	}
	if !strings.Contains(res.Reply, "Rp3.000.000") || !strings.Contains(res.Reply, "Rp2.500") {
		t.Fatalf("reply should explain nominal and fee split, got %q", res.Reply)
	}
	if strings.Contains(res.Reply, "[[emotion:") {
		t.Fatalf("emotion tag should be stripped from reply: %q", res.Reply)
	}

	// Pesan yang dikirim ke LLM harus memuat angka hasil baca backend.
	if len(llm.requests) == 0 {
		t.Fatal("expected LLM request")
	}
	var lastUser string
	for _, m := range llm.requests[0].Messages {
		if m.Role == "user" {
			if s, ok := m.Content.(string); ok {
				lastUser = s
			}
		}
	}
	if !strings.Contains(lastUser, "[CATATAN SISTEM — ANGKA BUKTI TRANSFER]") {
		t.Fatalf("expected backend note in user message, got %q", lastUser)
	}
	if !strings.Contains(lastUser, "Nominal transfer (uang yang benar-benar pindah): Rp3.000.000") {
		t.Fatalf("expected verified nominal in note, got %q", lastUser)
	}
}

func TestChatTransferProofDoesNotDuplicateCorrectDrafts(t *testing.T) {
	userID := uuid.New()
	fromID := uuid.New().String()
	toID := uuid.New().String()

	transfer := &TransactionDraftAction{
		Type:          "create_transfer",
		Title:         "Transfer ke Bank Jago",
		Amount:        3_000_000,
		FromAccountID: strPtr(fromID),
		ToAccountID:   strPtr(toID),
		Date:          "2026-12-30",
	}
	fee := &TransactionDraftAction{
		Type:        "create_transaction",
		TxType:      "expense",
		Scope:       "personal",
		Title:       "Biaya Transfer BI Fast",
		Amount:      2_500,
		AccountID:   strPtr(fromID),
		Description: "Biaya transfer BI Fast",
		Date:        "2026-12-30",
	}
	llm := &recordingLLMClient{
		responses: []CompletionResult{
			{ToolCalls: []ToolCall{
				{ID: "call_1", Type: "function", Function: ToolCallFunction{Name: "propose_transfer", Arguments: `{}`}},
				{ID: "call_2", Type: "function", Function: ToolCallFunction{Name: "propose_transaction", Arguments: `{}`}},
			}},
			{Content: "Transfer Rp3.000.000 sudah siap, biaya BI Fast Rp2.500 dicatat terpisah ya. [[emotion:happy]]"},
		},
	}
	exec := &seqDraftExecutor{drafts: []*TransactionDraftAction{transfer, fee}}
	svc := NewService(llm, exec, NewRateLimiter(10), 2048)

	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: livinTransferOCR})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Actions) != 2 {
		t.Fatalf("expected exactly 2 drafts without duplicate fee, got %d: %+v", len(res.Actions), res.Actions)
	}
	if res.Actions[0].Amount != 3_000_000 || res.Actions[1].Amount != 2_500 {
		t.Fatalf("amounts must stay correct: %+v", res.Actions)
	}
	if strings.Contains(res.Reply, "dicatat sebagai pengeluaran terpisah ya.") {
		t.Fatalf("reply should not be decorated when LLM already explained both amounts: %q", res.Reply)
	}
}

func TestChatTransferProofWithoutFeeDoesNotAddExpense(t *testing.T) {
	userID := uuid.New()
	fromID := uuid.New().String()
	toID := uuid.New().String()

	transfer := &TransactionDraftAction{
		Type:          "create_transfer",
		Title:         "Transfer Tabungan",
		Amount:        250_000,
		FromAccountID: strPtr(fromID),
		ToAccountID:   strPtr(toID),
		Date:          "2026-12-30",
	}
	llm := &recordingLLMClient{
		responses: []CompletionResult{
			{ToolCalls: []ToolCall{{ID: "call_1", Type: "function", Function: ToolCallFunction{Name: "propose_transfer", Arguments: `{}`}}}},
			{Content: "Draf transfer Rp250.000 sudah siap ya. [[emotion:happy]]"},
		},
	}
	exec := &seqDraftExecutor{drafts: []*TransactionDraftAction{transfer}}
	svc := NewService(llm, exec, NewRateLimiter(10), 2048)

	res, err := svc.Chat(context.Background(), userID, ChatRequest{
		Message: "[HASIL OCR STRUK]\nTransfer Berhasil\nNominal Transfer Rp 250.000\nTotal Transaksi Rp 250.000",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Actions) != 1 {
		t.Fatalf("expected only transfer draft when no fee, got %+v", res.Actions)
	}
	if res.Actions[0].Amount != 250_000 {
		t.Fatalf("unexpected amount: %v", res.Actions[0].Amount)
	}
}

// Simulasi kasus nyata: LLM salah memakai Total Transaksi sebagai nominal
// transfer, dengan teks OCR asli. Pengaman harus mengoreksi nominal dan
// menambah draf biaya terpisah.
func TestChatTransferProofRealOCRWrongLLMIsCorrected(t *testing.T) {
	cases := []struct {
		file       string
		nominal    float64
		fee        float64
		total      float64
		feeTitle   string
		feeAccount bool
	}{
		{"mandiri_livin_bifast.txt", 14_600_000, 2_500, 14_602_500, "Biaya Transfer BI Fast", true},
		{"mandiri_livin_lama.txt", 305_000, 6_500, 311_500, "Biaya Transfer Online", true},
		{"gopay_ke_bca.txt", 255_000, 2_500, 257_500, "Biaya Transfer", true},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "ocr_transfer", tc.file))
			if err != nil {
				t.Fatalf("read testdata: %v", err)
			}
			fromID := uuid.New().String()
			toID := uuid.New().String()
			wrong := &TransactionDraftAction{
				Type:          "create_transfer",
				Title:         "Transfer Antar Rekening",
				Amount:        tc.total,
				FromAccountID: strPtr(fromID),
				ToAccountID:   strPtr(toID),
				Date:          "2026-12-30",
			}
			llm := &recordingLLMClient{
				responses: []CompletionResult{
					{ToolCalls: []ToolCall{{ID: "call_1", Type: "function", Function: ToolCallFunction{Name: "propose_transfer", Arguments: `{}`}}}},
					{Content: "Draf transfer sudah siap ya. [[emotion:happy]]"},
				},
			}
			exec := &seqDraftExecutor{drafts: []*TransactionDraftAction{wrong}}
			svc := NewService(llm, exec, NewRateLimiter(10), 2048)

			res, err := svc.Chat(context.Background(), uuid.New(), ChatRequest{Message: "[HASIL OCR STRUK]\n" + string(raw)})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(res.Actions) != 2 {
				t.Fatalf("expected transfer + fee drafts, got %+v", res.Actions)
			}
			if res.Actions[0].Amount != tc.nominal {
				t.Errorf("transfer amount: want %v, got %v", tc.nominal, res.Actions[0].Amount)
			}
			fee := res.Actions[1]
			if fee.TxType != "expense" || fee.Amount != tc.fee {
				t.Errorf("fee draft: want expense %v, got %+v", tc.fee, fee)
			}
			if fee.Title != tc.feeTitle {
				t.Errorf("fee title: want %q, got %q", tc.feeTitle, fee.Title)
			}
			if tc.feeAccount && (fee.AccountID == nil || *fee.AccountID != fromID) {
				t.Errorf("fee draft should use source account %q, got %v", fromID, fee.AccountID)
			}
		})
	}
}

func TestEnrichTransferProofMessageSkippedForNonTransfer(t *testing.T) {
	msg := "[HASIL OCR STRUK]\nINDOMARET\nTotal Belanja Rp 12.000"
	info := ParseTransferProofOCR(msg)
	if got := enrichTransferProofMessage(msg, info); got != msg {
		t.Fatalf("non-transfer message should not be enriched, got %q", got)
	}
}
