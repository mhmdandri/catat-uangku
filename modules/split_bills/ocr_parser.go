package splitbills

import (
	"catatan-keuangan/modules/assistant"
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type ParsedReceiptItem struct {
	Name      string  `json:"name"`
	UnitPrice float64 `json:"unit_price"`
	Quantity  int     `json:"quantity"`
}

type ParsedReceiptResponse struct {
	Title          string              `json:"title"`
	TaxAmount      float64             `json:"tax_amount"`
	ServiceAmount  float64             `json:"service_amount"`
	DiscountAmount float64             `json:"discount_amount"`
	TotalAmount    float64             `json:"total_amount"`
	Items          []ParsedReceiptItem `json:"items"`
}

const receiptParserPrompt = `Kamu adalah parser struk belanja/restoran Indonesia.
Terima teks hasil OCR struk (mungkin mengandung typo kecil seperti O vs 0 atau huruf terpotong).
Tugasmu HANYA mengembalikan JSON valid tanpa teks tambahan dan tanpa markdown code fence:

{
  "title": "Nama toko atau restoran singkat",
  "tax_amount": 0,
  "service_amount": 0,
  "discount_amount": 0,
  "total_amount": 0,
  "items": [
    { "name": "Nama item", "unit_price": 0, "quantity": 1 }
  ]
}

Aturan:
- unit_price adalah harga SATUAN (angka bulat Rupiah tanpa titik/Rp). Jika struk hanya menampilkan harga total baris untuk qty > 1, bagi dengan quantity.
- Jangan masukkan baris SUBTOTAL, TOTAL, CASH, TUNAI, CASHLESS, KEMBALIAN, CHANGE, NET SALES, PAJAK, PPN, SERVICE, atau DISKON ke dalam array items.
- Jika struk menyatakan total/harga SUDAH TERMASUK PAJAK (misal "termasuk PAJAK", "trmasuk PAJAK", "inc. tax"), WAJIB isi tax_amount = 0 agar tidak dobel pajak.
- tax_amount untuk PPN/PB1/Tax (hanya jika belum termasuk di harga item), service_amount untuk Service Charge/Ongkir, discount_amount sebagai angka POSITIF.
- Jika tidak ada item yang terbaca jelas, kembalikan items kosong [].`

func ParseReceiptWithAI(ctx context.Context, client assistant.LLMClient, rawOCRText string) (ParsedReceiptResponse, error) {
	cleaned := strings.TrimSpace(rawOCRText)
	if cleaned == "" {
		return ParsedReceiptResponse{}, errors.New("teks hasil OCR tidak boleh kosong")
	}
	if len([]rune(cleaned)) > 4000 {
		cleaned = string([]rune(cleaned)[:4000])
	}
	if client == nil {
		return ParsedReceiptResponse{}, errors.New("layanan AI parser struk belum dikonfigurasi")
	}

	res, err := client.Complete(ctx, assistant.CompletionRequest{
		Messages: []assistant.LLMMessage{
			{Role: "system", Content: receiptParserPrompt},
			{Role: "user", Content: cleaned},
		},
		MaxTokens: 1024,
	})
	if err != nil {
		return ParsedReceiptResponse{}, err
	}

	rawJSON := stripMarkdownFence(res.Content)
	// Grab first {...} block defensively in case the model wrapped text around JSON
	if start := strings.Index(rawJSON, "{"); start >= 0 {
		if end := strings.LastIndex(rawJSON, "}"); end > start {
			rawJSON = rawJSON[start : end+1]
		}
	}

	var parsed ParsedReceiptResponse
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return ParsedReceiptResponse{}, errors.New("gagal membaca struktur item dari struk, silakan coba foto ulang atau isi manual")
	}

	parsed.Title = strings.TrimSpace(parsed.Title)
	if parsed.TaxAmount < 0 {
		parsed.TaxAmount = 0
	}
	if parsed.ServiceAmount < 0 {
		parsed.ServiceAmount = 0
	}
	if parsed.DiscountAmount < 0 {
		parsed.DiscountAmount = 0
	}

	validItems := make([]ParsedReceiptItem, 0, len(parsed.Items))
	for _, it := range parsed.Items {
		name := strings.TrimSpace(it.Name)
		if name == "" || it.UnitPrice <= 0 {
			continue
		}
		qty := it.Quantity
		if qty <= 0 {
			qty = 1
		}
		validItems = append(validItems, ParsedReceiptItem{
			Name:      name,
			UnitPrice: it.UnitPrice,
			Quantity:  qty,
		})
	}
	parsed.Items = validItems

	return parsed, nil
}

func stripMarkdownFence(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return trimmed
	}
	lines = lines[1:]
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

type TransferVerificationResult struct {
	DetectedAmount float64 `json:"detected_amount"`
	IsMatch        bool    `json:"is_match"`
	Summary        string  `json:"summary"`
}

const verifyTransferPrompt = `Kamu adalah verifikator bukti transfer bank/e-wallet Indonesia.
Terima teks hasil OCR bukti transfer (bisa ada typo kecil seperti O vs 0).
Tugasmu HANYA mengembalikan JSON valid tanpa teks tambahan dan tanpa markdown code fence:

{
  "detected_amount": 0,
  "summary": "Ringkasan singkat bank/nominal yang terbaca"
}

Aturan:
- detected_amount adalah NOMINAL TRANSFER UTAMA (bukan biaya admin jika terpisah, atau jika hanya ada satu total angka ambil angka itu) dalam angka bulat Rupiah tanpa titik/Rp.
- Jika tidak ada nominal yang jelas terbaca, kembalikan detected_amount = 0.`

func VerifyTransferProofWithAI(ctx context.Context, client assistant.LLMClient, rawOCRText string, expectedAmount float64) (TransferVerificationResult, error) {
	cleaned := strings.TrimSpace(rawOCRText)
	if cleaned == "" {
		return TransferVerificationResult{}, errors.New("teks OCR bukti transfer kosong")
	}
	if len([]rune(cleaned)) > 3000 {
		cleaned = string([]rune(cleaned)[:3000])
	}
	if client == nil {
		return TransferVerificationResult{}, errors.New("layanan AI verifikasi belum dikonfigurasi")
	}

	res, err := client.Complete(ctx, assistant.CompletionRequest{
		Messages: []assistant.LLMMessage{
			{Role: "system", Content: verifyTransferPrompt},
			{Role: "user", Content: cleaned},
		},
		MaxTokens: 256,
	})
	if err != nil {
		return TransferVerificationResult{}, err
	}

	rawJSON := stripMarkdownFence(res.Content)
	if start := strings.Index(rawJSON, "{"); start >= 0 {
		if end := strings.LastIndex(rawJSON, "}"); end > start {
			rawJSON = rawJSON[start : end+1]
		}
	}

	var parsed struct {
		DetectedAmount float64 `json:"detected_amount"`
		Summary        string  `json:"summary"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return TransferVerificationResult{}, errors.New("gagal membaca nominal dari bukti transfer")
	}

	diff := parsed.DetectedAmount - expectedAmount
	if diff < 0 {
		diff = -diff
	}
	// Allow tiny rounding tolerance of Rp100 (e.g., IDR rounding across split shares)
	isMatch := parsed.DetectedAmount > 0 && diff <= 100

	return TransferVerificationResult{
		DetectedAmount: parsed.DetectedAmount,
		IsMatch:        isMatch,
		Summary:        strings.TrimSpace(parsed.Summary),
	}, nil
}
