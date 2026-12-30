package assistant

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func queryFromHref(t *testing.T, href string) (string, url.Values) {
	t.Helper()
	parsed, err := url.Parse(href)
	if err != nil {
		t.Fatalf("invalid href %q: %v", href, err)
	}
	return parsed.Path, parsed.Query()
}

func TestComparePeriodsQuickLinks(t *testing.T) {
	result := `{
		"scope":"personal",
		"current":{"start_date":"2026-12-01","end_date":"2026-12-31","label":"Desember 2026"},
		"categories":{"expense":{"top_increases":[{"name":"Tagihan Rumah","delta":193900}],"top_decreases":[]}}
	}`
	links := buildQuickLinksFromToolResult("compare_periods", `{}`, result)
	if len(links) != 2 {
		t.Fatalf("expected 2 quick links, got %+v", links)
	}
	path, q := queryFromHref(t, links[0].Href)
	if path != "/dashboard/transactions" || q.Get("start_date") != "2026-12-01" || q.Get("end_date") != "2026-12-31" || q.Get("scope") != "personal" {
		t.Fatalf("unexpected period link: %s", links[0].Href)
	}
	if links[1].Label != "Lihat transaksi Tagihan Rumah" {
		t.Fatalf("unexpected category label: %q", links[1].Label)
	}
	_, q2 := queryFromHref(t, links[1].Href)
	if q2.Get("q") != "Tagihan Rumah" || q2.Get("type") != "expense" || q2.Get("start_date") != "2026-12-01" {
		t.Fatalf("unexpected category link query: %s", links[1].Href)
	}
}

func TestTrendForecastAndCategoryQuickLinks(t *testing.T) {
	trend := `{"scope":"all","periods":[{"label":"Nov","start_date":"2026-11-01","end_date":"2026-11-30"},{"label":"Des","start_date":"2026-12-01","end_date":"2026-12-31"}]}`
	links := buildQuickLinksFromToolResult("get_spending_trend", `{}`, trend)
	if len(links) != 1 || links[0].Label != "Lihat transaksi Des" {
		t.Fatalf("unexpected trend links: %+v", links)
	}
	_, q := queryFromHref(t, links[0].Href)
	if q.Get("start_date") != "2026-12-01" || q.Get("end_date") != "2026-12-31" || q.Get("scope") != "" {
		t.Fatalf("unexpected trend link query: %s", links[0].Href)
	}

	forecast := `{"scope":"personal","period":{"start_date":"2026-12-01","end_date":"2026-12-31"}}`
	links = buildQuickLinksFromToolResult("forecast_month_end", `{}`, forecast)
	if len(links) != 1 || links[0].Label != "Lihat transaksi periode ini" {
		t.Fatalf("unexpected forecast links: %+v", links)
	}

	catAvg := `{"scope":"group","period":{"start_date":"2026-12-01","end_date":"2026-12-31"},"categories":[{"category_name":"Belanja Bulanan","total":1051400}]}`
	links = buildQuickLinksFromToolResult("get_category_daily_average", `{}`, catAvg)
	if len(links) != 1 || links[0].Label != "Lihat transaksi Belanja Bulanan" {
		t.Fatalf("unexpected category links: %+v", links)
	}
	_, q = queryFromHref(t, links[0].Href)
	if q.Get("q") != "Belanja Bulanan" || q.Get("type") != "expense" || q.Get("scope") != "group" {
		t.Fatalf("unexpected category link query: %s", links[0].Href)
	}
}

func TestCategoryBreakdownQuickLink(t *testing.T) {
	args := `{"start_date":"2026-12-01","end_date":"2026-12-31","type":"expense","scope":"personal"}`
	result := `{"type":"expense","scope":"personal","grand_total":1093900,"items":[{"category_name":"Tagihan Rumah","total":1093900}]}`
	links := buildQuickLinksFromToolResult("get_category_breakdown", args, result)
	if len(links) != 1 || links[0].Label != "Lihat transaksi Tagihan Rumah" {
		t.Fatalf("unexpected category breakdown links: %+v", links)
	}
	_, q := queryFromHref(t, links[0].Href)
	if q.Get("q") != "Tagihan Rumah" || q.Get("type") != "expense" || q.Get("start_date") != "2026-12-01" || q.Get("scope") != "personal" {
		t.Fatalf("unexpected category breakdown query: %s", links[0].Href)
	}
}

func TestSearchAndSimulateQuickLinks(t *testing.T) {
	args := `{"query":"Kopi","type":"expense","start_date":"2026-12-01","end_date":"2026-12-31","scope":"personal"}`
	links := buildQuickLinksFromToolResult("search_transactions", args, `{"count":1,"items":[]}`)
	if len(links) != 1 || links[0].Label != "Lihat transaksi Kopi" {
		t.Fatalf("unexpected search links: %+v", links)
	}
	_, q := queryFromHref(t, links[0].Href)
	if q.Get("q") != "Kopi" || q.Get("type") != "expense" || q.Get("start_date") != "2026-12-01" || q.Get("scope") != "personal" {
		t.Fatalf("unexpected search link query: %s", links[0].Href)
	}

	simLinks := buildQuickLinksFromToolResult("simulate_purchase", `{}`, `{"item":"HP","assessment":"aman"}`)
	if len(simLinks) != 2 || simLinks[0].Href != "/dashboard/reports" || simLinks[1].Href != "/dashboard/accounts" {
		t.Fatalf("unexpected simulate links: %+v", simLinks)
	}
	simNoItem := buildQuickLinksFromToolResult("simulate_purchase", `{}`, `{"item":"","assessment":"aman"}`)
	if len(simNoItem) != 2 || simNoItem[0].Href != "/dashboard/reports" || simNoItem[1].Href != "/dashboard/accounts" {
		t.Fatalf("unexpected simulate links without item: %+v", simNoItem)
	}

	emptySearch := buildQuickLinksFromToolResult("search_transactions", `{}`, `{"count":0}`)
	if len(emptySearch) != 1 || emptySearch[0].Href != "/dashboard/transactions" {
		t.Fatalf("unexpected empty search link: %+v", emptySearch)
	}
}

func TestMergeQuickLinksDedupeAndCap(t *testing.T) {
	merged := mergeQuickLinks(
		[]QuickLink{{Label: "A", Href: "/a"}, {Label: "B", Href: "/b"}},
		[]QuickLink{{Label: "A lagi", Href: "/a"}, {Label: "C", Href: "/c"}, {Label: "D", Href: "/d"}},
	)
	if len(merged) != maxContextualQuickLinks {
		t.Fatalf("expected cap %d, got %d: %+v", maxContextualQuickLinks, len(merged), merged)
	}
	if merged[0].Href != "/a" || merged[1].Href != "/b" || merged[2].Href != "/c" {
		t.Fatalf("unexpected merge order: %+v", merged)
	}
}

func TestErrorToolResultProducesNoQuickLinks(t *testing.T) {
	for _, tool := range []string{"simulate_purchase", "compare_periods", "get_category_breakdown", "search_transactions"} {
		if got := buildQuickLinksFromToolResult(tool, `{}`, `{"error":"harga belum disebutkan"}`); len(got) != 0 {
			t.Fatalf("expected no quick links for error result of %s, got %+v", tool, got)
		}
	}
	if got := buildQuickLinksFromToolResult("simulate_purchase", `{}`, `{"item":"Motor","price":0}`); len(got) != 0 {
		t.Fatalf("expected no quick links without successful assessment, got %+v", got)
	}
}

func TestMalformedToolResultProducesNoQuickLinks(t *testing.T) {
	if got := buildQuickLinksFromToolResult("compare_periods", `{}`, `not-json`); len(got) != 0 {
		t.Fatalf("expected no links for malformed JSON, got %+v", got)
	}
	if got := buildQuickLinksFromToolResult("unknown_tool", `{}`, `{"ok":true}`); len(got) != 0 {
		t.Fatalf("expected no links for unknown tool, got %+v", got)
	}
	link := buildTransactionLink(map[string]string{"q": "Kopi", "evil": "x", "scope": "all"})
	if strings.Contains(link, "evil") || strings.Contains(link, "scope=") {
		t.Fatalf("unexpected unsafe transaction link: %s", link)
	}
}

type quickLinkFakeExecutor struct{}

func (e *quickLinkFakeExecutor) InitialSnapshot(context.Context, uuid.UUID) map[string]any {
	return map[string]any{}
}

func (e *quickLinkFakeExecutor) Execute(context.Context, uuid.UUID, ToolCall) (string, *TransactionDraftAction, error) {
	return `{"scope":"personal","current":{"period":{"start_date":"2026-12-01","end_date":"2026-12-31"}},"categories":{"expense":{"top_increases":[],"top_decreases":[]}}}`, nil, nil
}

func TestServiceCollectsContextualQuickLinks(t *testing.T) {
	userID := uuid.New()
	llm := &fakeLLMClient{responses: []CompletionResult{
		{ToolCalls: []ToolCall{{
			ID:   "call_compare",
			Type: "function",
			Function: ToolCallFunction{
				Name:      "compare_periods",
				Arguments: `{"scope":"personal"}`,
			},
		}}},
		{Content: "Pengeluaran naik. [[emotion:balanced]]"},
	}}
	svc := NewService(llm, &quickLinkFakeExecutor{}, NewRateLimiter(10), 2048)
	res, err := svc.Chat(context.Background(), userID, ChatRequest{Message: "bandingkan periode"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.QuickLinks) == 0 {
		t.Fatal("expected contextual quick links from compare_periods result")
	}
	path, q := queryFromHref(t, res.QuickLinks[0].Href)
	if path != "/dashboard/transactions" || q.Get("start_date") != "2026-12-01" || q.Get("end_date") != "2026-12-31" {
		t.Fatalf("unexpected quick link href: %s", res.QuickLinks[0].Href)
	}
}
