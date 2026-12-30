package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

const maxContextualQuickLinks = 3

func buildTransactionLink(filters map[string]string) string {
	values := url.Values{}
	for key, value := range filters {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		switch key {
		case "q", "start_date", "end_date":
			values.Set(key, trimmed)
		case "type":
			if trimmed == "income" || trimmed == "expense" {
				values.Set(key, trimmed)
			}
		case "scope":
			if trimmed == "personal" || trimmed == "group" {
				values.Set(key, trimmed)
			}
		}
	}
	href := "/dashboard/transactions"
	if encoded := values.Encode(); encoded != "" {
		href += "?" + encoded
	}
	return href
}

func quickLinkScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "personal", "group":
		return strings.ToLower(strings.TrimSpace(scope))
	default:
		return ""
	}
}

func mergeQuickLinks(existing, incoming []QuickLink) []QuickLink {
	result := make([]QuickLink, 0, maxContextualQuickLinks)
	seenHref := map[string]bool{}
	for _, link := range append(append([]QuickLink{}, existing...), incoming...) {
		link.Label = strings.TrimSpace(link.Label)
		link.Href = strings.TrimSpace(link.Href)
		if link.Label == "" || link.Href == "" || seenHref[link.Href] {
			continue
		}
		seenHref[link.Href] = true
		result = append(result, link)
		if len(result) >= maxContextualQuickLinks {
			break
		}
	}
	return result
}

func buildQuickLinksFromToolResult(toolName, argsJSON, resultJSON string) []QuickLink {
	if strings.TrimSpace(resultJSON) == "" {
		return nil
	}
	var envelope map[string]any
	if json.Unmarshal([]byte(resultJSON), &envelope) == nil {
		if errVal, ok := envelope["error"]; ok && errVal != nil {
			if msg, isString := errVal.(string); !isString || strings.TrimSpace(msg) != "" {
				return nil
			}
		}
	}
	switch toolName {
	case "compare_periods":
		var res struct {
			Scope   string `json:"scope"`
			Current struct {
				StartDate string `json:"start_date"`
				EndDate   string `json:"end_date"`
				Period    struct {
					StartDate string `json:"start_date"`
					EndDate   string `json:"end_date"`
				} `json:"period"`
			} `json:"current"`
			Categories struct {
				Expense struct {
					TopIncreases []struct {
						Name string `json:"name"`
					} `json:"top_increases"`
					TopDecreases []struct {
						Name string `json:"name"`
					} `json:"top_decreases"`
				} `json:"expense"`
			} `json:"categories"`
		}
		if json.Unmarshal([]byte(resultJSON), &res) != nil {
			return nil
		}
		scope := quickLinkScope(res.Scope)
		startDate := res.Current.StartDate
		endDate := res.Current.EndDate
		if startDate == "" {
			startDate = res.Current.Period.StartDate
		}
		if endDate == "" {
			endDate = res.Current.Period.EndDate
		}
		baseFilters := map[string]string{
			"start_date": startDate,
			"end_date":   endDate,
			"scope":      scope,
		}
		if baseFilters["start_date"] == "" && baseFilters["end_date"] == "" {
			return nil
		}
		links := []QuickLink{{
			Label: "Lihat transaksi periode ini",
			Href:  buildTransactionLink(baseFilters),
		}}
		categoryName := ""
		if len(res.Categories.Expense.TopIncreases) > 0 {
			categoryName = res.Categories.Expense.TopIncreases[0].Name
		} else if len(res.Categories.Expense.TopDecreases) > 0 {
			categoryName = res.Categories.Expense.TopDecreases[0].Name
		}
		if strings.TrimSpace(categoryName) != "" {
			links = append(links, QuickLink{
				Label: fmt.Sprintf("Lihat transaksi %s", categoryName),
				Href: buildTransactionLink(map[string]string{
					"q":          categoryName,
					"type":       "expense",
					"start_date": startDate,
					"end_date":   endDate,
					"scope":      scope,
				}),
			})
		}
		return links

	case "get_spending_trend":
		var res struct {
			Scope   string `json:"scope"`
			Periods []struct {
				Label     string `json:"label"`
				StartDate string `json:"start_date"`
				EndDate   string `json:"end_date"`
			} `json:"periods"`
		}
		if json.Unmarshal([]byte(resultJSON), &res) != nil || len(res.Periods) == 0 {
			return nil
		}
		last := res.Periods[len(res.Periods)-1]
		if last.StartDate == "" && last.EndDate == "" {
			return nil
		}
		label := "Lihat transaksi periode ini"
		if strings.TrimSpace(last.Label) != "" {
			label = fmt.Sprintf("Lihat transaksi %s", last.Label)
		}
		return []QuickLink{{
			Label: label,
			Href: buildTransactionLink(map[string]string{
				"start_date": last.StartDate,
				"end_date":   last.EndDate,
				"scope":      quickLinkScope(res.Scope),
			}),
		}}

	case "forecast_month_end":
		var res struct {
			Scope  string `json:"scope"`
			Period struct {
				StartDate string `json:"start_date"`
				EndDate   string `json:"end_date"`
			} `json:"period"`
		}
		if json.Unmarshal([]byte(resultJSON), &res) != nil {
			return nil
		}
		if res.Period.StartDate == "" && res.Period.EndDate == "" {
			return nil
		}
		return []QuickLink{{
			Label: "Lihat transaksi periode ini",
			Href: buildTransactionLink(map[string]string{
				"start_date": res.Period.StartDate,
				"end_date":   res.Period.EndDate,
				"scope":      quickLinkScope(res.Scope),
			}),
		}}

	case "get_category_daily_average":
		var res struct {
			Scope  string `json:"scope"`
			Period struct {
				StartDate string `json:"start_date"`
				EndDate   string `json:"end_date"`
			} `json:"period"`
			Categories []struct {
				CategoryName string `json:"category_name"`
			} `json:"categories"`
		}
		if json.Unmarshal([]byte(resultJSON), &res) != nil {
			return nil
		}
		if len(res.Categories) == 0 || strings.TrimSpace(res.Categories[0].CategoryName) == "" {
			return nil
		}
		name := res.Categories[0].CategoryName
		return []QuickLink{{
			Label: fmt.Sprintf("Lihat transaksi %s", name),
			Href: buildTransactionLink(map[string]string{
				"q":          name,
				"type":       "expense",
				"start_date": res.Period.StartDate,
				"end_date":   res.Period.EndDate,
				"scope":      quickLinkScope(res.Scope),
			}),
		}}

	case "get_category_breakdown":
		var args struct {
			StartDate string `json:"start_date"`
			EndDate   string `json:"end_date"`
			Type      string `json:"type"`
			Scope     string `json:"scope"`
		}
		var res struct {
			Type  string `json:"type"`
			Scope string `json:"scope"`
			Items []struct {
				CategoryName string `json:"category_name"`
			} `json:"items"`
		}
		if json.Unmarshal([]byte(argsJSON), &args) != nil || json.Unmarshal([]byte(resultJSON), &res) != nil {
			return nil
		}
		txType := strings.ToLower(strings.TrimSpace(args.Type))
		if txType != "income" && txType != "expense" {
			txType = strings.ToLower(strings.TrimSpace(res.Type))
		}
		if txType != "income" && txType != "expense" {
			txType = "expense"
		}
		scope := quickLinkScope(args.Scope)
		if scope == "" {
			scope = quickLinkScope(res.Scope)
		}
		filters := map[string]string{
			"type":       txType,
			"start_date": args.StartDate,
			"end_date":   args.EndDate,
			"scope":      scope,
		}
		if len(res.Items) > 0 && strings.TrimSpace(res.Items[0].CategoryName) != "" {
			name := res.Items[0].CategoryName
			filters["q"] = name
			return []QuickLink{{
				Label: fmt.Sprintf("Lihat transaksi %s", name),
				Href:  buildTransactionLink(filters),
			}}
		}
		if strings.TrimSpace(args.StartDate) != "" || strings.TrimSpace(args.EndDate) != "" {
			return []QuickLink{{
				Label: "Lihat transaksi periode ini",
				Href:  buildTransactionLink(filters),
			}}
		}
		return nil

	case "search_transactions":
		var args struct {
			Query     string `json:"query"`
			Type      string `json:"type"`
			StartDate string `json:"start_date"`
			EndDate   string `json:"end_date"`
			Scope     string `json:"scope"`
		}
		_ = json.Unmarshal([]byte(argsJSON), &args)
		filters := map[string]string{
			"q":          args.Query,
			"type":       args.Type,
			"start_date": args.StartDate,
			"end_date":   args.EndDate,
			"scope":      quickLinkScope(args.Scope),
		}
		label := "Buka halaman transaksi"
		if strings.TrimSpace(args.Query) != "" {
			label = fmt.Sprintf("Lihat transaksi %s", strings.TrimSpace(args.Query))
		} else if strings.TrimSpace(args.Type) != "" || strings.TrimSpace(args.StartDate) != "" {
			label = "Lihat hasil di halaman transaksi"
		}
		return []QuickLink{{
			Label: label,
			Href:  buildTransactionLink(filters),
		}}

	case "simulate_purchase":
		var res struct {
			Assessment string `json:"assessment"`
		}
		if json.Unmarshal([]byte(resultJSON), &res) != nil || strings.TrimSpace(res.Assessment) == "" {
			return nil
		}
		return []QuickLink{
			{Label: "Lihat ringkasan keuangan", Href: "/dashboard/reports"},
			{Label: "Cek saldo rekening", Href: "/dashboard/accounts"},
		}
	}
	return nil
}
