package assistant

import (
	"catatan-keuangan/modules/common"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const forecastDisclaimer = "Proyeksi ini hanya estimasi berdasarkan pola pengeluaran saat ini."

// AnalyticsToolDefinitions returns the read-only analysis tools.
func AnalyticsToolDefinitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Type: "function",
			Function: ToolFunctionSchema{
				Name:        "compare_periods",
				Description: "Membandingkan pemasukan, pengeluaran, arus kas, dan kategori antara satu periode dengan periode sebelumnya. Untuk periode berjalan, perbandingan utama memakai porsi hari yang sama (same elapsed days) agar adil. Wajib dipakai untuk pertanyaan perbandingan periode.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"scope": map[string]any{
							"type":        "string",
							"enum":        []string{"personal", "group", "all"},
							"description": "Scope transaksi (default personal).",
						},
						"group_id": map[string]any{
							"type":        "string",
							"description": "UUID grup opsional; jika diisi memakai periode grup dan memvalidasi keanggotaan.",
						},
						"period_offset": map[string]any{
							"type":        "integer",
							"description": "0 = periode berjalan vs sebelumnya (default); -1 = periode lalu vs sebelumnya; minimal -12.",
							"minimum":     -12,
							"maximum":     0,
						},
						"include_categories": map[string]any{
							"type":        "boolean",
							"description": "Sertakan kategori yang naik/turun (default true).",
						},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunctionSchema{
				Name:        "get_spending_trend",
				Description: "Mengambil tren pemasukan/pengeluaran beberapa periode terakhir, termasuk rata-rata, min/max, arah tren, dan perubahan dari periode sebelumnya. Wajib dipakai untuk pertanyaan tren beberapa bulan.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"months": map[string]any{
							"type":        "integer",
							"description": "Jumlah periode termasuk periode berjalan (2 sampai 12, default 6).",
							"minimum":     2,
							"maximum":     12,
						},
						"scope": map[string]any{
							"type":        "string",
							"enum":        []string{"personal", "group", "all"},
							"description": "Scope transaksi (default personal).",
						},
						"group_id": map[string]any{
							"type":        "string",
							"description": "UUID grup opsional.",
						},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunctionSchema{
				Name:        "forecast_month_end",
				Description: "Mengestimasi total pengeluaran sampai akhir periode berjalan berdasarkan rata-rata harian, ditambah pembanding rata-rata historis. Hasil selalu berupa estimasi.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"scope": map[string]any{
							"type":        "string",
							"enum":        []string{"personal", "group", "all"},
							"description": "Scope transaksi (default personal).",
						},
						"group_id": map[string]any{
							"type":        "string",
							"description": "UUID grup opsional.",
						},
					},
				},
			},
		},
		{
			Type: "function",
			Function: ToolFunctionSchema{
				Name:        "get_category_daily_average",
				Description: "Menghitung total dan rata-rata pengeluaran per hari untuk kategori pengeluaran yang dipilih (category_ids). Hanya kategori yang dipilih yang dihitung; jangan menebak kategori, tanyakan ke pengguna jika belum jelas.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"category_ids": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Daftar UUID kategori pengeluaran milik pengguna (1 sampai 10 kategori).",
							"minItems":    1,
							"maxItems":    10,
						},
						"period_offset": map[string]any{
							"type":        "integer",
							"description": "0 = periode berjalan (default), -1 = periode lalu, dst.",
							"minimum":     -12,
							"maximum":     0,
						},
						"scope": map[string]any{
							"type":        "string",
							"enum":        []string{"personal", "group", "all"},
							"description": "Scope transaksi (default personal).",
						},
						"group_id": map[string]any{
							"type":        "string",
							"description": "UUID grup opsional.",
						},
					},
					"required": []string{"category_ids"},
				},
			},
		},
	}
}

type analyticsPeriod struct {
	Start        time.Time
	EndExclusive time.Time
	StartDay     int
	Scope        string
	GroupID      *uuid.UUID
}

type analyticsTxRow struct {
	Date         time.Time
	Type         string
	TotalAmount  float64
	CategoryID   string
	CategoryName string
}

type periodMetricsSummary struct {
	TotalIncome      float64 `json:"total_income"`
	TotalExpense     float64 `json:"total_expense"`
	NetCashflow      float64 `json:"net_cashflow"`
	TransactionCount int64   `json:"transaction_count"`
}

func normalizeAnalyticsScope(raw string) string {
	scope := strings.ToLower(strings.TrimSpace(raw))
	if scope != "group" && scope != "all" {
		return "personal"
	}
	return scope
}

func clampPeriodOffset(offset int) int {
	if offset > 0 {
		return 0
	}
	if offset < -12 {
		return -12
	}
	return offset
}

func clampAnalyticsMonths(months int) int {
	if months <= 0 {
		return 6
	}
	if months < 2 {
		return 2
	}
	if months > 12 {
		return 12
	}
	return months
}

func (e *DBToolExecutor) resolveUserStartDay(userID uuid.UUID) int {
	if e.userPeriodLookup == nil {
		return 1
	}
	return common.NormalizePeriodStartDay(e.userPeriodLookup(userID))
}

func (e *DBToolExecutor) resolveAnalyticsPeriod(
	ctx context.Context,
	userID uuid.UUID,
	scopeRaw string,
	groupIDRaw string,
) (analyticsPeriod, error) {
	scope := normalizeAnalyticsScope(scopeRaw)
	startDay := e.resolveUserStartDay(userID)
	var groupID *uuid.UUID

	if trimmed := strings.TrimSpace(groupIDRaw); trimmed != "" {
		gid, err := uuid.Parse(trimmed)
		if err != nil {
			return analyticsPeriod{}, errors.New("group_id tidak valid")
		}
		if ok, _ := e.isActiveGroupMember(ctx, userID, gid); !ok {
			return analyticsPeriod{}, errors.New("kamu bukan anggota grup ini")
		}
		var row struct {
			PeriodStartDay int
		}
		if err := e.db.WithContext(ctx).Table("groups").
			Select("period_start_day").
			Where("id = ?", gid).
			Scan(&row).Error; err == nil && row.PeriodStartDay > 0 {
			startDay = common.NormalizePeriodStartDay(row.PeriodStartDay)
		}
		groupID = &gid
		scope = "group"
	}

	return analyticsPeriod{StartDay: startDay, Scope: scope, GroupID: groupID}, nil
}

func (e *DBToolExecutor) analyticsTxQuery(
	ctx context.Context,
	userID uuid.UUID,
	period analyticsPeriod,
	start time.Time,
	endExclusive time.Time,
) *gorm.DB {
	q := e.db.WithContext(ctx).
		Table("transactions t").
		Joins("LEFT JOIN categories c ON c.id = t.category_id").
		Select("t.date AS date, t.type AS type, t.total_amount AS total_amount, COALESCE(t.category_id::text, '') AS category_id, COALESCE(c.name, '') AS category_name").
		Where("t.is_transfer = ?", false).
		Where("t.date >= ? AND t.date < ?", start, endExclusive)

	if period.GroupID != nil {
		q = q.Where("t.scope = ? AND t.group_id = ?", "group", *period.GroupID)
		return q
	}

	switch period.Scope {
	case "group":
		q = q.Where(
			"t.scope = ? AND EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = t.group_id AND gm.user_id = ? AND gm.is_active = true)",
			"group", userID,
		)
	case "all":
		q = q.Where(
			"((t.scope = ? AND t.created_by_user_id = ?) OR (t.scope = ? AND EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = t.group_id AND gm.user_id = ? AND gm.is_active = true)))",
			"personal", userID, "group", userID,
		)
	default:
		q = q.Where("t.created_by_user_id = ? AND t.scope = ?", userID, "personal")
	}
	return q
}

func (e *DBToolExecutor) fetchAnalyticsRows(
	ctx context.Context,
	userID uuid.UUID,
	period analyticsPeriod,
	start time.Time,
	endExclusive time.Time,
) ([]analyticsTxRow, error) {
	var rows []analyticsTxRow
	err := e.analyticsTxQuery(ctx, userID, period, start, endExclusive).Scan(&rows).Error
	return rows, err
}

func aggregatePeriodMetrics(rows []analyticsTxRow, start, endExclusive time.Time) periodMetricsSummary {
	loc := start.Location()
	var summary periodMetricsSummary
	for _, row := range rows {
		d := row.Date.In(loc)
		if d.Before(start) || !d.Before(endExclusive) {
			continue
		}
		summary.TransactionCount++
		switch row.Type {
		case "income":
			summary.TotalIncome += row.TotalAmount
		case "expense":
			summary.TotalExpense += math.Abs(row.TotalAmount)
		}
	}
	summary.NetCashflow = summary.TotalIncome - summary.TotalExpense
	return summary
}

func jakartaNow() time.Time {
	return time.Now().In(common.JakartaLocation())
}

func startOfJakartaDay(t time.Time) time.Time {
	inLoc := t.In(common.JakartaLocation())
	return time.Date(inLoc.Year(), inLoc.Month(), inLoc.Day(), 0, 0, 0, 0, common.JakartaLocation())
}

func daysBetween(start, endExclusive time.Time) int {
	if !endExclusive.After(start) {
		return 0
	}
	return int(math.Round(endExclusive.Sub(start).Hours() / 24))
}

func daysElapsedInclusive(start, now time.Time) int {
	startDay := startOfJakartaDay(start)
	today := startOfJakartaDay(now)
	if today.Before(startDay) {
		return 0
	}
	return int(math.Round(today.Sub(startDay).Hours()/24)) + 1
}

func clampInt(v, min, max int) int {
	if max < min {
		return min
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func periodInfoMap(start, endExclusive time.Time, startDay int) map[string]any {
	info := common.BuildPeriodInfo(start, endExclusive, startDay)
	return map[string]any{
		"start_date": info.StartDate,
		"end_date":   info.EndDate,
		"label":      info.Label,
	}
}

type changeSummary struct {
	Amount  float64  `json:"amount"`
	Percent *float64 `json:"percent"`
}

func computeChange(current, previous float64) changeSummary {
	change := changeSummary{Amount: roundOneDecimal(current - previous)}
	if previous != 0 {
		pct := roundOneDecimal(((current - previous) / previous) * 100)
		change.Percent = &pct
	}
	return change
}

func computeDailyAverage(total float64, days int) float64 {
	if days <= 0 {
		return 0
	}
	return roundOneDecimal(total / float64(days))
}

func computeExpenseForecast(spent float64, daysElapsed, daysTotal int) (dailyAverage, projected, projectedRemaining float64) {
	if daysElapsed <= 0 {
		daysElapsed = 1
	}
	if daysTotal < daysElapsed {
		daysTotal = daysElapsed
	}
	dailyAverage = computeDailyAverage(spent, daysElapsed)
	projected = roundOneDecimal((spent / float64(daysElapsed)) * float64(daysTotal))
	projectedRemaining = roundOneDecimal(projected - spent)
	return dailyAverage, projected, projectedRemaining
}

func forecastReliability(daysElapsed, historicalPeriods int) string {
	if daysElapsed < 5 || historicalPeriods == 0 {
		return "low"
	}
	if daysElapsed < 10 {
		return "medium"
	}
	return "high"
}

func (e *DBToolExecutor) comparePeriods(ctx context.Context, userID uuid.UUID, rawArgs string) (map[string]any, error) {
	var args struct {
		Scope             string `json:"scope"`
		GroupID           string `json:"group_id"`
		PeriodOffset      int    `json:"period_offset"`
		IncludeCategories *bool  `json:"include_categories"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return map[string]any{"error": "argumen compare_periods tidak valid"}, nil
	}
	period, err := e.resolveAnalyticsPeriod(ctx, userID, args.Scope, args.GroupID)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}

	offset := clampPeriodOffset(args.PeriodOffset)
	now := jakartaNow()
	currentStart, currentEnd := common.ShiftedPeriodBoundsJakarta(now, period.StartDay, offset)
	previousStart, previousEnd := common.ShiftedPeriodBoundsJakarta(now, period.StartDay, offset-1)

	currentDays := daysBetween(currentStart, currentEnd)
	previousDays := daysBetween(previousStart, previousEnd)
	isCurrentPartial := offset == 0
	elapsedDays := currentDays
	currentQueryEnd := currentEnd
	if isCurrentPartial {
		elapsedDays = clampInt(daysElapsedInclusive(currentStart, now), 1, currentDays)
		tomorrow := startOfJakartaDay(now).AddDate(0, 0, 1)
		if tomorrow.Before(currentQueryEnd) {
			currentQueryEnd = tomorrow
		}
	}
	prevSameDays := elapsedDays
	if !isCurrentPartial {
		prevSameDays = previousDays
	}
	prevSameEnd := previousStart.AddDate(0, 0, clampInt(prevSameDays, 1, previousDays))
	if prevSameEnd.After(previousEnd) {
		prevSameEnd = previousEnd
	}

	currentRows, err := e.fetchAnalyticsRows(ctx, userID, period, currentStart, currentQueryEnd)
	if err != nil {
		return map[string]any{"error": "gagal mengambil data periode berjalan"}, nil
	}
	previousRowsAll, err := e.fetchAnalyticsRows(ctx, userID, period, previousStart, previousEnd)
	if err != nil {
		return map[string]any{"error": "gagal mengambil data periode sebelumnya"}, nil
	}
	prevSameRows := make([]analyticsTxRow, 0, len(previousRowsAll))
	for _, row := range previousRowsAll {
		if row.Date.Before(prevSameEnd) {
			prevSameRows = append(prevSameRows, row)
		}
	}

	currentMetrics := aggregatePeriodMetrics(currentRows, currentStart, currentQueryEnd)
	prevSameMetrics := aggregatePeriodMetrics(prevSameRows, previousStart, prevSameEnd)
	prevFullMetrics := aggregatePeriodMetrics(previousRowsAll, previousStart, previousEnd)

	includeCategories := true
	if args.IncludeCategories != nil {
		includeCategories = *args.IncludeCategories
	}
	out := map[string]any{
		"scope":              period.Scope,
		"group_id":           uuidPtrString(period.GroupID),
		"period_start_day":   period.StartDay,
		"basis":              "same_elapsed_days",
		"elapsed_days":       elapsedDays,
		"current":            withMetricsMap(periodInfoMap(currentStart, currentEnd, period.StartDay), currentMetrics, elapsedDays),
		"previous_same_span": withMetricsMap(periodInfoMap(previousStart, prevSameEnd, period.StartDay), prevSameMetrics, daysBetween(previousStart, prevSameEnd)),
		"previous_full":      withMetricsMap(periodInfoMap(previousStart, previousEnd, period.StartDay), prevFullMetrics, previousDays),
		"change": map[string]any{
			"basis":   "previous_same_span",
			"income":  computeChange(currentMetrics.TotalIncome, prevSameMetrics.TotalIncome),
			"expense": computeChange(currentMetrics.TotalExpense, prevSameMetrics.TotalExpense),
			"net":     computeChange(currentMetrics.NetCashflow, prevSameMetrics.NetCashflow),
		},
		"has_current_data":  currentMetrics.TransactionCount > 0,
		"has_previous_data": prevFullMetrics.TransactionCount > 0,
	}
	if !isCurrentPartial {
		out["basis"] = "full_periods"
		out["change"].(map[string]any)["basis"] = "previous_full"
	}
	if includeCategories {
		out["categories"] = map[string]any{
			"expense": compareExpenseCategories(currentRows, prevSameRows),
		}
	}
	return out, nil
}

func uuidPtrString(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

func withMetricsMap(period map[string]any, metrics periodMetricsSummary, days int) map[string]any {
	period["total_income"] = roundOneDecimal(metrics.TotalIncome)
	period["total_expense"] = roundOneDecimal(metrics.TotalExpense)
	period["net_cashflow"] = roundOneDecimal(metrics.NetCashflow)
	period["transaction_count"] = metrics.TransactionCount
	period["elapsed_days"] = days
	return period
}

type categoryComparison struct {
	CategoryID string   `json:"category_id"`
	Name       string   `json:"name"`
	Current    float64  `json:"current"`
	Previous   float64  `json:"previous"`
	Delta      float64  `json:"delta"`
	Percent    *float64 `json:"percent"`
}

func compareExpenseCategories(currentRows, previousRows []analyticsTxRow) map[string]any {
	type agg struct {
		name  string
		total float64
	}
	sum := func(rows []analyticsTxRow) map[string]agg {
		result := map[string]agg{}
		for _, row := range rows {
			if row.Type != "expense" {
				continue
			}
			key := row.CategoryID
			if key == "" {
				key = "uncategorized"
			}
			a := result[key]
			if a.name == "" {
				a.name = row.CategoryName
			}
			if a.name == "" {
				a.name = "Tanpa Kategori"
			}
			a.total += math.Abs(row.TotalAmount)
			result[key] = a
		}
		return result
	}
	cur := sum(currentRows)
	prev := sum(previousRows)

	increases := make([]categoryComparison, 0)
	decreases := make([]categoryComparison, 0)
	newCategories := make([]map[string]any, 0)
	seen := map[string]bool{}
	for id, c := range cur {
		seen[id] = true
		p := prev[id]
		delta := c.total - p.total
		item := categoryComparison{
			CategoryID: id,
			Name:       c.name,
			Current:    roundOneDecimal(c.total),
			Previous:   roundOneDecimal(p.total),
			Delta:      roundOneDecimal(delta),
		}
		if p.total != 0 {
			pct := roundOneDecimal((delta / p.total) * 100)
			item.Percent = &pct
			if delta > 0 {
				increases = append(increases, item)
			} else if delta < 0 {
				decreases = append(decreases, item)
			}
		} else if c.total > 0 {
			newCategories = append(newCategories, map[string]any{
				"category_id": id,
				"name":        c.name,
				"current":     roundOneDecimal(c.total),
			})
		}
	}
	for id, p := range prev {
		if seen[id] || p.total == 0 {
			continue
		}
		item := categoryComparison{
			CategoryID: id,
			Name:       p.name,
			Current:    0,
			Previous:   roundOneDecimal(p.total),
			Delta:      roundOneDecimal(-p.total),
		}
		pct := -100.0
		item.Percent = &pct
		decreases = append(decreases, item)
	}
	sortCategoryComparisons(increases, true)
	sortCategoryComparisons(decreases, false)
	if len(increases) > 5 {
		increases = increases[:5]
	}
	if len(decreases) > 5 {
		decreases = decreases[:5]
	}
	if len(newCategories) > 5 {
		newCategories = newCategories[:5]
	}
	return map[string]any{
		"top_increases":  increases,
		"top_decreases":  decreases,
		"new_categories": newCategories,
	}
}

func sortCategoryComparisons(items []categoryComparison, descending bool) {
	sort.SliceStable(items, func(i, j int) bool {
		if descending {
			return math.Abs(items[i].Delta) > math.Abs(items[j].Delta)
		}
		return items[i].Delta < items[j].Delta
	})
}

type trendPeriod struct {
	Label            string  `json:"label"`
	StartDate        string  `json:"start_date"`
	EndDate          string  `json:"end_date"`
	Income           float64 `json:"income"`
	Expense          float64 `json:"expense"`
	Net              float64 `json:"net"`
	TransactionCount int64   `json:"transaction_count"`
	IsPartial        bool    `json:"is_partial"`
}

func summarizeTrendExpense(completed []trendPeriod) map[string]any {
	stats := map[string]any{
		"completed_period_count": len(completed),
		"average":                nil,
		"min":                    nil,
		"max":                    nil,
		"latest_completed":       nil,
		"direction":              "insufficient_data",
		"method":                 "latest_vs_previous",
		"change_from_previous":   nil,
	}
	if len(completed) > 0 {
		var sum, minVal, maxVal float64
		for i, p := range completed {
			if i == 0 || p.Expense < minVal {
				minVal = p.Expense
			}
			if i == 0 || p.Expense > maxVal {
				maxVal = p.Expense
			}
			sum += p.Expense
		}
		stats["average"] = roundOneDecimal(sum / float64(len(completed)))
		stats["min"] = roundOneDecimal(minVal)
		stats["max"] = roundOneDecimal(maxVal)
		stats["latest_completed"] = roundOneDecimal(completed[len(completed)-1].Expense)
	}
	if len(completed) >= 2 {
		latest := completed[len(completed)-1].Expense
		prev := completed[len(completed)-2].Expense
		change := computeChange(latest, prev)
		stats["change_from_previous"] = change
		diff := latest - prev
		flatThreshold := 1000.0
		direction := "flat"
		absPct := math.Inf(1)
		if change.Percent != nil {
			absPct = math.Abs(*change.Percent)
		}
		if math.Abs(diff) >= flatThreshold && (change.Percent == nil || absPct >= 1) {
			if diff > 0 {
				direction = "up"
			} else if diff < 0 {
				direction = "down"
			}
		}
		stats["direction"] = direction
	}
	return stats
}

func (e *DBToolExecutor) spendingTrend(ctx context.Context, userID uuid.UUID, rawArgs string) (map[string]any, error) {
	var args struct {
		Months  int    `json:"months"`
		Scope   string `json:"scope"`
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return map[string]any{"error": "argumen get_spending_trend tidak valid"}, nil
	}
	period, err := e.resolveAnalyticsPeriod(ctx, userID, args.Scope, args.GroupID)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	months := clampAnalyticsMonths(args.Months)
	now := jakartaNow()
	windows := common.BuildPeriodSeriesJakarta(now, period.StartDay, months)
	if len(windows) == 0 {
		return map[string]any{"error": "tidak ada periode yang bisa dihitung"}, nil
	}
	rows, err := e.fetchAnalyticsRows(ctx, userID, period, windows[0].Start, windows[len(windows)-1].EndExclusive)
	if err != nil {
		return map[string]any{"error": "gagal mengambil data tren"}, nil
	}

	points := make([]trendPeriod, len(windows))
	for i, w := range windows {
		points[i] = trendPeriod{
			Label:     w.Label,
			StartDate: w.Start.Format("2006-01-02"),
			EndDate:   w.InclusiveEnd.Format("2006-01-02"),
			IsPartial: i == len(windows)-1,
		}
	}
	loc := windows[0].Start.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		for i, w := range windows {
			if d.Before(w.Start) || !d.Before(w.EndExclusive) {
				continue
			}
			points[i].TransactionCount++
			switch row.Type {
			case "income":
				points[i].Income += row.TotalAmount
			case "expense":
				points[i].Expense += math.Abs(row.TotalAmount)
			}
			break
		}
	}
	for i := range points {
		points[i].Income = roundOneDecimal(points[i].Income)
		points[i].Expense = roundOneDecimal(points[i].Expense)
		points[i].Net = roundOneDecimal(points[i].Income - points[i].Expense)
	}

	completed := make([]trendPeriod, 0, len(points))
	if len(points) > 0 {
		completed = append(completed, points[:len(points)-1]...)
	}
	stats := summarizeTrendExpense(completed)

	var currentPartial map[string]any
	if len(points) > 0 {
		last := points[len(points)-1]
		currentPartial = map[string]any{
			"label":      last.Label,
			"expense":    last.Expense,
			"is_partial": true,
		}
	}
	return map[string]any{
		"scope":            period.Scope,
		"group_id":         uuidPtrString(period.GroupID),
		"months":           months,
		"period_start_day": period.StartDay,
		"periods":          points,
		"expense_stats":    stats,
		"current_partial":  currentPartial,
		"has_enough_data":  len(completed) >= 2,
	}, nil
}

func (e *DBToolExecutor) forecastMonthEnd(ctx context.Context, userID uuid.UUID, rawArgs string) (map[string]any, error) {
	var args struct {
		Scope   string `json:"scope"`
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return map[string]any{"error": "argumen forecast_month_end tidak valid"}, nil
	}
	period, err := e.resolveAnalyticsPeriod(ctx, userID, args.Scope, args.GroupID)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	now := jakartaNow()
	start, endExclusive := common.ShiftedPeriodBoundsJakarta(now, period.StartDay, 0)
	daysTotal := clampInt(daysBetween(start, endExclusive), 1, 366)
	daysElapsed := clampInt(daysElapsedInclusive(start, now), 1, daysTotal)
	daysRemaining := daysTotal - daysElapsed

	tomorrow := startOfJakartaDay(now).AddDate(0, 0, 1)
	queryEnd := endExclusive
	if tomorrow.Before(queryEnd) {
		queryEnd = tomorrow
	}
	currentRows, err := e.fetchAnalyticsRows(ctx, userID, period, start, queryEnd)
	if err != nil {
		return map[string]any{"error": "gagal mengambil data periode berjalan"}, nil
	}
	currentMetrics := aggregatePeriodMetrics(currentRows, start, queryEnd)
	spent := currentMetrics.TotalExpense
	dailyAvg, projected, projectedRemaining := computeExpenseForecast(spent, daysElapsed, daysTotal)

	// Historical reference: up to 3 completed periods before the current one.
	historyWindows := common.BuildPeriodSeriesJakarta(now, period.StartDay, 4)
	historicalPeriods := 0
	historicalSum := 0.0
	var historicalAverage any = nil
	if len(historyWindows) >= 2 {
		prevWindows := historyWindows[:len(historyWindows)-1]
		historyRows, histErr := e.fetchAnalyticsRows(ctx, userID, period, prevWindows[0].Start, prevWindows[len(prevWindows)-1].EndExclusive)
		if histErr == nil {
			loc := prevWindows[0].Start.Location()
			expenses := make([]float64, len(prevWindows))
			for _, row := range historyRows {
				d := row.Date.In(loc)
				for i, w := range prevWindows {
					if d.Before(w.Start) || !d.Before(w.EndExclusive) {
						continue
					}
					if row.Type == "expense" {
						expenses[i] += math.Abs(row.TotalAmount)
					}
					break
				}
			}
			for _, exp := range expenses {
				if exp > 0 {
					historicalPeriods++
					historicalSum += exp
				}
			}
			if historicalPeriods > 0 {
				historicalAverage = roundOneDecimal(historicalSum / float64(historicalPeriods))
			}
		}
	}

	info := common.BuildPeriodInfo(start, endExclusive, period.StartDay)
	return map[string]any{
		"scope":    period.Scope,
		"group_id": uuidPtrString(period.GroupID),
		"period": map[string]any{
			"start_date":     info.StartDate,
			"end_date":       info.EndDate,
			"label":          info.Label,
			"days_total":     daysTotal,
			"days_elapsed":   daysElapsed,
			"days_remaining": daysRemaining,
		},
		"spent_so_far":        roundOneDecimal(spent),
		"daily_average":       dailyAvg,
		"projected_expense":   projected,
		"projected_remaining": projectedRemaining,
		"historical_reference": map[string]any{
			"average_expense": historicalAverage,
			"periods_used":    historicalPeriods,
		},
		"reliability": forecastReliability(daysElapsed, historicalPeriods),
		"is_estimate": true,
		"disclaimer":  forecastDisclaimer,
	}, nil
}

type categoryAverageRow struct {
	CategoryID       string  `json:"category_id"`
	CategoryName     string  `json:"category_name"`
	Total            float64 `json:"total"`
	TransactionCount int64   `json:"transaction_count"`
	DailyAverage     float64 `json:"daily_average"`
}

func (e *DBToolExecutor) categoryDailyAverage(ctx context.Context, userID uuid.UUID, rawArgs string) (map[string]any, error) {
	var args struct {
		CategoryIDs  []string `json:"category_ids"`
		PeriodOffset int      `json:"period_offset"`
		Scope        string   `json:"scope"`
		GroupID      string   `json:"group_id"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return map[string]any{"error": "argumen get_category_daily_average tidak valid"}, nil
	}
	if len(args.CategoryIDs) == 0 {
		return map[string]any{"error": "category_ids wajib diisi minimal 1 kategori"}, nil
	}
	if len(args.CategoryIDs) > 10 {
		return map[string]any{"error": "category_ids maksimal 10 kategori"}, nil
	}
	period, err := e.resolveAnalyticsPeriod(ctx, userID, args.Scope, args.GroupID)
	if err != nil {
		return map[string]any{"error": err.Error()}, nil
	}
	offset := clampPeriodOffset(args.PeriodOffset)
	start, endExclusive := common.ShiftedPeriodBoundsJakarta(jakartaNow(), period.StartDay, offset)
	today := jakartaNow()
	daysTotal := clampInt(daysBetween(start, endExclusive), 1, 366)
	isPartial := offset == 0
	daysElapsed := daysTotal
	queryEnd := endExclusive
	if isPartial {
		daysElapsed = clampInt(daysElapsedInclusive(start, today), 1, daysTotal)
		tomorrow := startOfJakartaDay(today).AddDate(0, 0, 1)
		if tomorrow.Before(queryEnd) {
			queryEnd = tomorrow
		}
	}

	ids := make([]uuid.UUID, 0, len(args.CategoryIDs))
	names := make(map[uuid.UUID]string, len(args.CategoryIDs))
	seen := map[uuid.UUID]bool{}
	for _, raw := range args.CategoryIDs {
		parsed, parseErr := uuid.Parse(strings.TrimSpace(raw))
		if parseErr != nil {
			return map[string]any{"error": "category_ids berisi UUID yang tidak valid"}, nil
		}
		if seen[parsed] {
			continue
		}
		seen[parsed] = true
		name, ok := e.accessibleExpenseCategoryName(ctx, userID, period, parsed)
		if !ok {
			return map[string]any{"error": fmt.Sprintf("kategori %s tidak ditemukan atau bukan kategori pengeluaran milikmu", parsed)}, nil
		}
		ids = append(ids, parsed)
		names[parsed] = name
	}

	type row struct {
		CategoryID       string
		Total            float64
		TransactionCount int64
	}
	var rows []row
	q := e.analyticsTxQuery(ctx, userID, period, start, queryEnd).
		Where("t.type = ?", "expense").
		Where("t.category_id IN ?", ids).
		Select("t.category_id::text AS category_id, COALESCE(SUM(ABS(t.total_amount)), 0) AS total, COUNT(t.id) AS transaction_count").
		Group("t.category_id")
	if err := q.Scan(&rows).Error; err != nil {
		return map[string]any{"error": "gagal menghitung rata-rata kategori"}, nil
	}
	byID := map[string]row{}
	for _, r := range rows {
		byID[r.CategoryID] = r
	}
	var combinedTotal float64
	var combinedCount int64
	categoryNames := make([]string, 0, len(ids))
	categories := make([]categoryAverageRow, 0, len(ids))
	for _, id := range ids {
		r := byID[id.String()]
		combinedTotal += r.Total
		combinedCount += r.TransactionCount
		name := names[id]
		categoryNames = append(categoryNames, name)
		categories = append(categories, categoryAverageRow{
			CategoryID:       id.String(),
			CategoryName:     name,
			Total:            roundOneDecimal(r.Total),
			TransactionCount: r.TransactionCount,
			DailyAverage:     computeDailyAverage(r.Total, daysElapsed),
		})
	}
	for i := 0; i < len(categories); i++ {
		for j := i + 1; j < len(categories); j++ {
			if categories[j].Total > categories[i].Total {
				categories[i], categories[j] = categories[j], categories[i]
			}
		}
	}
	info := common.BuildPeriodInfo(start, endExclusive, period.StartDay)
	return map[string]any{
		"scope":    period.Scope,
		"group_id": uuidPtrString(period.GroupID),
		"period": map[string]any{
			"start_date":   info.StartDate,
			"end_date":     info.EndDate,
			"label":        info.Label,
			"days_total":   daysTotal,
			"days_elapsed": daysElapsed,
			"is_partial":   isPartial,
		},
		"categories": categories,
		"combined": map[string]any{
			"total":             roundOneDecimal(combinedTotal),
			"transaction_count": combinedCount,
			"daily_average":     computeDailyAverage(combinedTotal, daysElapsed),
			"category_names":    categoryNames,
		},
		"has_data": combinedCount > 0,
	}, nil
}

func (e *DBToolExecutor) accessibleExpenseCategoryName(
	ctx context.Context,
	userID uuid.UUID,
	period analyticsPeriod,
	categoryID uuid.UUID,
) (string, bool) {
	var row struct {
		Name        string
		Type        string
		GroupID     *uuid.UUID
		OwnerUserID *uuid.UUID
	}
	err := e.db.WithContext(ctx).Table("categories").
		Select("name, type, group_id, owner_user_id").
		Where("id = ?", categoryID).
		Scan(&row).Error
	if err != nil || strings.TrimSpace(row.Name) == "" || row.Type != "expense" {
		return "", false
	}
	if row.GroupID == nil && row.OwnerUserID == nil {
		return row.Name, true
	}
	if row.GroupID == nil {
		if period.GroupID != nil {
			return "", false
		}
		return row.Name, row.OwnerUserID != nil && *row.OwnerUserID == userID
	}
	if period.GroupID != nil && *period.GroupID != *row.GroupID {
		return "", false
	}
	ok, _ := e.isActiveGroupMember(ctx, userID, *row.GroupID)
	if !ok {
		return "", false
	}
	return row.Name, true
}

type StarterSuggestionsProvider interface {
	StarterSuggestions(ctx context.Context, userID uuid.UUID) ([]string, error)
}

func (e *DBToolExecutor) StarterSuggestions(ctx context.Context, userID uuid.UUID) ([]string, error) {
	var count int64
	hasAccounts := false
	if err := e.db.WithContext(ctx).Table("accounts a").
		Where("a.is_active = ?", true).
		Where("((a.scope = ? AND a.owner_user_id = ?) OR (a.scope = ? AND EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = a.group_id AND gm.user_id = ? AND gm.is_active = true)))", "personal", userID, "group", userID).
		Count(&count).Error; err == nil && count > 0 {
		hasAccounts = true
	}

	hasTransactions := false
	count = 0
	if err := e.db.WithContext(ctx).Table("transactions t").
		Where("t.is_transfer = ?", false).
		Where("((t.scope = ? AND t.created_by_user_id = ?) OR (t.scope = ? AND EXISTS (SELECT 1 FROM group_members gm WHERE gm.group_id = t.group_id AND gm.user_id = ? AND gm.is_active = true)))", "personal", userID, "group", userID).
		Count(&count).Error; err == nil && count > 0 {
		hasTransactions = true
	}

	hasGroups := false
	count = 0
	if err := e.db.WithContext(ctx).Table("group_members").
		Where("user_id = ? AND is_active = ?", userID, true).
		Count(&count).Error; err == nil && count > 0 {
		hasGroups = true
	}

	return buildStarterPrompts(hasAccounts, hasTransactions, hasGroups), nil
}
