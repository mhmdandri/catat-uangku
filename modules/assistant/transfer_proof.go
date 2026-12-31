package assistant

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TransferProofInfo adalah hasil baca deterministik dari teks OCR bukti
// transfer. Dipakai untuk menjaga nominal transfer tetap "Nominal Transfer"
// (bukan Total Transaksi yang sudah termasuk biaya admin/BI Fast).
type TransferProofInfo struct {
	IsTransferProof bool
	Nominal         float64
	Fee             float64
	Total           float64
	Method          string
}

// TransferFeeCategoryProvider opsional. Jika executor menyediakannya, draf
// biaya transfer otomatis memakai kategori biaya/admin yang cocok.
type TransferFeeCategoryProvider interface {
	TransferFeeCategoryID(ctx context.Context, userID uuid.UUID) *string
}

var (
	rupiahAmountRe = regexp.MustCompile(`(?i)\b(?:rp\.?|idr)\s*([0-9][0-9.,]*)`)
	biFastRe       = regexp.MustCompile(`(?i)\bbi[\s-]?fast\b`)
	rtgsRe         = regexp.MustCompile(`(?i)\brtgs\b`)
	sknRe          = regexp.MustCompile(`(?i)\bskn\b`)
)

var (
	transferNominalLabels = []string{"nominal transfer", "jumlah transfer", "nominal dikirim", "nominal ditransfer", "nominal", "jumlah"}
	transferFeeLabels     = []string{"biaya transaksi", "biaya admin", "biaya layanan", "biaya transfer", "biaya tambahan", "admin fee", "biaya"}
	transferTotalLabels   = []string{
		"total transaksi", "total transfer", "total pembayaran", "total bayar",
		"jumlah yang di debit", "total pengurangan", "total debit", "total dana keluar", "total",
	}
)

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// containsLabel mencari frasa label dengan batas kata, supaya "total" tidak
// cocok dengan "subtotal" dan "biaya" tidak cocok dengan "biayai".
func containsLabel(lower, label string) bool {
	from := 0
	for {
		i := strings.Index(lower[from:], label)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(label)
		beforeOK := i == 0 || !isASCIILetter(lower[i-1])
		afterOK := end >= len(lower) || !isASCIILetter(lower[end])
		if beforeOK && afterOK {
			return true
		}
		from = i + 1
	}
}

func containsAnyLabel(lower string, labels []string) bool {
	for _, label := range labels {
		if containsLabel(lower, label) {
			return true
		}
	}
	return false
}

// Format ribuan Indonesia memakai titik (3.000.000 atau 3.000.000,00),
// sedangkan sebagian struk lama memakai format Inggris (305,000.00).
var (
	enThousandsRe = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d+)?$`)
	idThousandsRe = regexp.MustCompile(`^\d{1,3}(\.\d{3})+(,\d+)?$`)
)

func parseRupiahAmount(token string) float64 {
	s := strings.TrimSpace(token)
	s = strings.ReplaceAll(s, " ", "")
	switch {
	case enThousandsRe.MatchString(s):
		if idx := strings.Index(s, "."); idx >= 0 {
			s = s[:idx]
		}
		s = strings.ReplaceAll(s, ",", "")
	case idThousandsRe.MatchString(s):
		if idx := strings.Index(s, ","); idx >= 0 {
			s = s[:idx]
		}
		s = strings.ReplaceAll(s, ".", "")
	default:
		if idx := strings.Index(s, ","); idx >= 0 {
			s = s[:idx]
		}
		s = strings.ReplaceAll(s, ".", "")
	}
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func extractRupiah(line string) (float64, bool) {
	m := rupiahAmountRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	v := parseRupiahAmount(m[1])
	if v <= 0 {
		return 0, false
	}
	return v, true
}

// ParseTransferProofOCR membaca teks hasil OCR bukti transfer. Aman dipanggil
// untuk teks apa pun: teks struk belanja biasa akan mengembalikan
// IsTransferProof=false.
func ParseTransferProofOCR(text string) TransferProofInfo {
	info := TransferProofInfo{}
	normalized := strings.ReplaceAll(text, "\u00a0", " ")
	rawLines := strings.Split(normalized, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		l = strings.TrimSpace(strings.Join(strings.Fields(l), " "))
		if l != "" {
			lines = append(lines, l)
		}
	}
	lowerAll := strings.ToLower(strings.Join(lines, "\n"))
	if lowerAll == "" {
		return info
	}

	allLabels := make([]string, 0, len(transferNominalLabels)+len(transferFeeLabels)+len(transferTotalLabels)+1)
	allLabels = append(allLabels, transferNominalLabels...)
	allLabels = append(allLabels, transferFeeLabels...)
	allLabels = append(allLabels, transferTotalLabels...)
	allLabels = append(allLabels, "metode transfer", "metode pengiriman", "metode")

	amountFrom := func(idx int) (float64, bool) {
		if v, ok := extractRupiah(lines[idx]); ok {
			return v, true
		}
		// Nilai kadang ada di baris berikutnya (tata letak tabel hasil OCR).
		for j := idx + 1; j < len(lines) && j <= idx+2; j++ {
			if containsAnyLabel(strings.ToLower(lines[j]), allLabels) {
				break
			}
			if v, ok := extractRupiah(lines[j]); ok {
				return v, true
			}
		}
		return 0, false
	}

	var (
		nominalFound, feeFound, totalFound   bool
		sawBiayaTransaksi, sawTotalTransaksi bool
	)
	strongTransferMarker := false

	for i, line := range lines {
		lower := strings.ToLower(line)
		nominalLine := containsAnyLabel(lower, transferNominalLabels)
		// "Jumlah yang di Debit"/"Jumlah Pengurangan" adalah total, bukan nominal.
		if nominalLine && containsLabel(lower, "jumlah") &&
			!containsLabel(lower, "jumlah transfer") &&
			(containsLabel(lower, "debit") || containsLabel(lower, "pengurangan") || containsLabel(lower, "total")) {
			nominalLine = false
		}
		if !nominalFound && nominalLine {
			nominalFound = true
			if containsLabel(lower, "nominal transfer") || containsLabel(lower, "jumlah transfer") || containsLabel(lower, "nominal dikirim") || containsLabel(lower, "nominal ditransfer") {
				strongTransferMarker = true
			}
			if v, ok := amountFrom(i); ok {
				info.Nominal = v
			}
		}
		if !feeFound && containsAnyLabel(lower, transferFeeLabels) {
			feeFound = true
			if containsLabel(lower, "biaya transaksi") {
				sawBiayaTransaksi = true
			}
			if v, ok := amountFrom(i); ok {
				info.Fee = v
			}
		}
		if !totalFound && containsAnyLabel(lower, transferTotalLabels) {
			totalFound = true
			if containsLabel(lower, "total transaksi") {
				sawTotalTransaksi = true
			}
			if containsLabel(lower, "jumlah yang di debit") || containsLabel(lower, "total pengurangan") || containsLabel(lower, "total debit") || containsLabel(lower, "total dana keluar") {
				strongTransferMarker = true
			}
			if v, ok := amountFrom(i); ok {
				info.Total = v
			}
		}
		if containsLabel(lower, "metode transfer") || containsLabel(lower, "metode pengiriman") {
			strongTransferMarker = true
		}
	}

	if strings.Contains(lowerAll, "transfer berhasil") {
		strongTransferMarker = true
	}
	if !strongTransferMarker && sawBiayaTransaksi && sawTotalTransaksi && strings.Contains(lowerAll, "transfer") {
		strongTransferMarker = true
	}
	if !strongTransferMarker {
		return info
	}

	// Sebagian struk hanya menampilkan total + biaya tanpa baris nominal.
	if info.Nominal == 0 && info.Total > 0 && info.Fee > 0 && info.Total > info.Fee {
		info.Nominal = info.Total - info.Fee
	}
	if info.Total == 0 && info.Nominal > 0 && info.Fee > 0 {
		info.Total = info.Nominal + info.Fee
	}
	if info.Fee > 0 && info.Nominal > 0 && info.Fee >= info.Nominal {
		// Angka biaya tidak masuk akal dibanding nominal; abaikan biaya.
		info.Fee = 0
	}
	if info.Nominal <= 0 {
		return info
	}

	info.IsTransferProof = true
	switch {
	case biFastRe.MatchString(lowerAll):
		info.Method = "BI Fast"
	case rtgsRe.MatchString(lowerAll):
		info.Method = "RTGS"
	case sknRe.MatchString(lowerAll):
		info.Method = "SKN"
	case containsLabel(lowerAll, "jenis transfer") && containsLabel(lowerAll, "online"):
		info.Method = "Online"
	}
	return info
}

func amountsClose(a, b float64) bool {
	return math.Abs(a-b) <= 1
}

func formatRupiahID(amount float64) string {
	v := int64(math.Round(amount))
	neg := v < 0
	if neg {
		v = -v
	}
	digits := strconv.FormatInt(v, 10)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(d)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// enrichTransferProofMessage menempelkan angka hasil baca backend ke pesan
// pengguna sebelum dikirim ke LLM, supaya model tidak salah mengira Total
// Transaksi sebagai nominal transfer.
func enrichTransferProofMessage(message string, info TransferProofInfo) string {
	if !info.IsTransferProof {
		return message
	}
	var b strings.Builder
	b.WriteString(message)
	b.WriteString("\n\n[CATATAN SISTEM — ANGKA BUKTI TRANSFER]")
	b.WriteString("\nNominal transfer (uang yang benar-benar pindah): Rp" + formatRupiahID(info.Nominal))
	if info.Fee > 0 {
		feeLine := "\nBiaya transaksi: Rp" + formatRupiahID(info.Fee)
		if info.Method != "" {
			feeLine += " (" + info.Method + ")"
		}
		b.WriteString(feeLine)
		if info.Total > 0 {
			b.WriteString("\nTotal transaksi (nominal + biaya): Rp" + formatRupiahID(info.Total))
		}
		b.WriteString("\nAturan wajib: nominal propose_transfer adalah nominal transfer di atas, JANGAN memakai total transaksi. Buat juga propose_transaction bertipe expense secara terpisah sebesar biaya transaksi, dari rekening asal yang sama, untuk mencatat biaya transfer tersebut.")
	} else {
		b.WriteString("\nTidak ada biaya transaksi terpisah yang perlu dicatat.")
	}
	b.WriteString("\n[/CATATAN SISTEM]")
	return b.String()
}

func todayWIBDate() string {
	return time.Now().In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02")
}

// applyTransferProofGuard adalah pengaman terakhir setelah LLM menjawab:
// - nominal draf transfer yang masih memakai Total Transaksi dikoreksi ke Nominal;
// - draf pengeluaran terpisah untuk biaya transfer ditambahkan bila belum ada.
func applyTransferProofGuard(
	ctx context.Context,
	userID uuid.UUID,
	executor ToolExecutor,
	info TransferProofInfo,
	drafts []AssistantAction,
) ([]AssistantAction, bool) {
	if !info.IsTransferProof || len(drafts) == 0 {
		return drafts, false
	}
	out := append([]AssistantAction(nil), drafts...)
	changed := false

	if info.Nominal > 0 && info.Fee > 0 && info.Total > 0 && amountsClose(info.Total, info.Nominal+info.Fee) {
		for i := range out {
			if out[i].Type != "create_transfer" {
				continue
			}
			if amountsClose(out[i].Amount, info.Total) && !amountsClose(out[i].Amount, info.Nominal) {
				out[i].Amount = info.Nominal
				changed = true
			}
		}
	}

	if info.Fee > 0 {
		transferIdx := -1
		for i := range out {
			if out[i].Type == "create_transfer" {
				transferIdx = i
				break
			}
		}
		hasFeeDraft := false
		for _, d := range out {
			if d.Type == "create_transaction" && d.TxType == "expense" && amountsClose(d.Amount, info.Fee) {
				hasFeeDraft = true
				break
			}
		}
		if transferIdx >= 0 && !hasFeeDraft {
			transfer := out[transferIdx]
			feeDraft := AssistantAction{
				Type:        "create_transaction",
				TxType:      "expense",
				Scope:       "personal",
				Title:       "Biaya Transfer",
				Amount:      info.Fee,
				Description: "Biaya transaksi transfer",
				AccountID:   transfer.FromAccountID,
				Date:        transfer.Date,
			}
			if info.Method != "" {
				feeDraft.Title = "Biaya Transfer " + info.Method
				feeDraft.Description = "Biaya transaksi transfer " + info.Method
			}
			if feeDraft.Date == "" {
				feeDraft.Date = todayWIBDate()
			}
			if provider, ok := executor.(TransferFeeCategoryProvider); ok {
				if cid := provider.TransferFeeCategoryID(ctx, userID); cid != nil && strings.TrimSpace(*cid) != "" {
					feeDraft.CategoryID = cid
				}
			}
			out = append(out, feeDraft)
			changed = true
		}
	}

	return out, changed
}

// decorateTransferFeeReply memastikan balasan Nata menyebut pemisahan nominal
// transfer dan biaya saat pengaman di atas mengubah/menambah draf.
func decorateTransferFeeReply(reply string, info TransferProofInfo, changed bool) string {
	if !changed || info.Fee <= 0 || info.Nominal <= 0 {
		return reply
	}
	nominalStr := "Rp" + formatRupiahID(info.Nominal)
	feeStr := "Rp" + formatRupiahID(info.Fee)
	if strings.Contains(reply, nominalStr) && strings.Contains(reply, feeStr) {
		return reply
	}
	addition := fmt.Sprintf("Nominal transfer %s dan biaya transfer %s dicatat sebagai pengeluaran terpisah ya.", nominalStr, feeStr)
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return addition
	}
	return trimmed + " " + addition
}
