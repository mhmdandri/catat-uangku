package splitbills

import (
	"context"
	"os"
	"testing"
	"time"

	"catatan-keuangan/modules/assistant"
)

func TestLiveParseReceiptMcD(t *testing.T) {
	apiKey := os.Getenv("NATA_AI_API_KEY")
	baseURL := os.Getenv("NATA_AI_BASE_URL")
	model := os.Getenv("NATA_AI_MODEL")
	if apiKey == "" || baseURL == "" || model == "" {
		t.Skip("NATA_AI_API_KEY / NATA_AI_BASE_URL / NATA_AI_MODEL not set; skipping live test")
	}

	client := assistant.NewOpenAICompatClient(baseURL, apiKey, model, 1024)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rawOCR := `McDonald's Pasir Koja
PT. Rekso Nasional Food
ORD #46 -REG #1- 21/03/2025 12:41:49
1 Reusable Bag Hitam (+) 5,000
2 Promo PaNas 2 Krispy M 55,000
1 Promo PaNas 2 Spicy M 27,500
1 Add On McFlurry Oreo 5,000
3 Promo PaNas 2 Spicy M 82,500
1 Takeaway Charge (+) 2,000
Take-Out Tot(trmasuk PAJAK) 177,000
Cashless BCA 177,000
Change 0
Net Sales 160,853
PB1 10% 15,454
PPN 11% 693`

	start := time.Now()
	parsed, err := ParseReceiptWithAI(ctx, client, rawOCR)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ParseReceiptWithAI failed: %v", err)
	}

	t.Logf("Duration: %s", elapsed.Round(time.Millisecond))
	t.Logf("Title: %q | Tax: %.0f | Service: %.0f | Discount: %.0f", parsed.Title, parsed.TaxAmount, parsed.ServiceAmount, parsed.DiscountAmount)
	var sum float64
	for _, it := range parsed.Items {
		sub := it.UnitPrice * float64(it.Quantity)
		sum += sub
		t.Logf("  - %dx %s @ %.0f = %.0f", it.Quantity, it.Name, it.UnitPrice, sub)
	}
	t.Logf("Items sum: %.0f (Receipt total: 177000)", sum)
}
