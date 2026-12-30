package assistant

import "strings"

const (
	maxStarterPrompts  = 4
	maxFollowUpPrompts = 3
)

var defaultStarterPrompts = []string{
	"Apa yang bisa Nata bantu?",
	"Catat pengeluaran ",
}

func DefaultStarterPrompts() []string {
	return append([]string(nil), defaultStarterPrompts...)
}

func appendUniquePrompt(prompts []string, prompt string, limit int) []string {
	if strings.TrimSpace(prompt) == "" {
		return prompts
	}
	if len(prompts) >= limit {
		return prompts
	}
	for _, existing := range prompts {
		if existing == prompt {
			return prompts
		}
	}
	return append(prompts, prompt)
}

func buildStarterPrompts(hasAccounts, hasTransactions, hasGroups bool) []string {
	if !hasAccounts && !hasTransactions && !hasGroups {
		return DefaultStarterPrompts()
	}
	prompts := make([]string, 0, maxStarterPrompts)
	if hasTransactions {
		prompts = appendUniquePrompt(prompts, "Bandingkan periode ini dengan sebelumnya", maxStarterPrompts)
		prompts = appendUniquePrompt(prompts, "Proyeksi pengeluaran akhir periode", maxStarterPrompts)
		prompts = appendUniquePrompt(prompts, "Pengeluaran terbesar bulan ini apa?", maxStarterPrompts)
	} else if hasAccounts {
		prompts = appendUniquePrompt(prompts, "Cek saldo semua rekening saya", maxStarterPrompts)
	}
	if hasGroups && len(prompts) < maxStarterPrompts-1 {
		prompts = appendUniquePrompt(prompts, "Rekap pengeluaran grup bulan ini", maxStarterPrompts)
	}
	if hasAccounts {
		if len(prompts) >= maxStarterPrompts {
			prompts = prompts[:maxStarterPrompts-1]
		}
		// Action prompt intentionally keeps trailing space so user can type nominal.
		prompt := "Catat pengeluaran "
		if !containsPrompt(prompts, prompt) {
			prompts = append(prompts, prompt)
		}
	}
	if len(prompts) == 0 {
		return DefaultStarterPrompts()
	}
	return prompts
}

func containsPrompt(prompts []string, target string) bool {
	for _, p := range prompts {
		if p == target {
			return true
		}
	}
	return false
}

func BuildSuggestedPrompts(usedTools []string, draftCount int) []string {
	if draftCount > 0 {
		return []string{"Lihat transaksi terbaru", "Catat pengeluaran lain"}
	}
	used := make(map[string]bool, len(usedTools))
	for _, tool := range usedTools {
		used[tool] = true
	}
	prompts := make([]string, 0, maxFollowUpPrompts)
	if used["compare_periods"] {
		prompts = appendUniquePrompt(prompts, "Lihat tren beberapa periode", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Proyeksi akhir periode", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Tampilkan transaksi kategori teratas", maxFollowUpPrompts)
	}
	if used["get_spending_trend"] {
		prompts = appendUniquePrompt(prompts, "Bandingkan periode ini dengan sebelumnya", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Proyeksi akhir periode", maxFollowUpPrompts)
	}
	if used["forecast_month_end"] {
		prompts = appendUniquePrompt(prompts, "Bandingkan dengan periode lalu", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Lihat kategori terbesar periode ini", maxFollowUpPrompts)
	}
	if used["get_category_daily_average"] {
		prompts = appendUniquePrompt(prompts, "Bandingkan periode ini dengan sebelumnya", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Lihat tren beberapa periode", maxFollowUpPrompts)
	}
	if used["search_transactions"] {
		prompts = appendUniquePrompt(prompts, "Bandingkan periode ini dengan sebelumnya", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Proyeksi akhir periode", maxFollowUpPrompts)
	}
	if used["simulate_purchase"] {
		prompts = appendUniquePrompt(prompts, "Coba skenario lain", maxFollowUpPrompts)
		prompts = appendUniquePrompt(prompts, "Lihat ringkasan arus kas", maxFollowUpPrompts)
	}
	if len(prompts) == 0 {
		return nil
	}
	return prompts
}
