package reports

import (
	"catatan-keuangan/modules/accounts"
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/groups"
	"catatan-keuangan/modules/transactions"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
)

const (
	defaultTrendMonths = 6
	maxTrendMonths     = 12
	defaultColorHex    = "#6B7280"
	defaultIconName    = "Circle"
	defaultCurrency    = "IDR"
)

type ReportQueryOptions struct {
	StartDate    *time.Time
	EndDate      *time.Time
	Preset       string
	PeriodOffset int
	Months       int
}

type Service interface {
	GetFinancialReport(userID uuid.UUID, startDate, endDate time.Time, months int) (FinancialReportResponse, error)
	GetFinancialReportWithOptions(userID uuid.UUID, opts ReportQueryOptions) (FinancialReportResponse, error)
}

type service struct {
	repo             Repository
	groupRepo        groups.Repository
	userPeriodLookup func(userID uuid.UUID) int
	nowFunc          func() time.Time
}

func NewService(repo Repository, groupRepo groups.Repository) *service {
	return &service{
		repo:      repo,
		groupRepo: groupRepo,
		nowFunc:   time.Now,
	}
}

func (s *service) WithUserPeriodLookup(fn func(userID uuid.UUID) int) *service {
	s.userPeriodLookup = fn
	return s
}

func (s *service) resolveUserPeriodStartDay(userID uuid.UUID) int {
	if s.userPeriodLookup == nil {
		return 1
	}
	return common.NormalizePeriodStartDay(s.userPeriodLookup(userID))
}

func (s *service) GetFinancialReport(userID uuid.UUID, startDate, endDate time.Time, months int) (FinancialReportResponse, error) {
	return s.GetFinancialReportWithOptions(userID, ReportQueryOptions{
		StartDate: &startDate,
		EndDate:   &endDate,
		Months:    months,
	})
}

func (s *service) resolveScopeBounds(now time.Time, startDay int, opts ReportQueryOptions) (time.Time, time.Time, error) {
	loc := common.JakartaLocation()
	if opts.StartDate != nil && opts.EndDate != nil {
		return opts.StartDate.In(loc), opts.EndDate.In(loc), nil
	}
	return common.PresetPeriodBoundsJakarta(now, startDay, opts.Preset, opts.PeriodOffset)
}

func (s *service) GetFinancialReportWithOptions(userID uuid.UUID, opts ReportQueryOptions) (FinancialReportResponse, error) {
	months := clampMonths(opts.Months)
	nowFn := s.nowFunc
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	personalStartDay := s.resolveUserPeriodStartDay(userID)

	personalStart, personalEnd, err := s.resolveScopeBounds(now, personalStartDay, opts)
	if err != nil {
		return FinancialReportResponse{}, err
	}

	userGroups, err := s.groupRepo.FindGroupByUserID(userID)
	if err != nil {
		return FinancialReportResponse{}, err
	}

	groupIDs := make([]uuid.UUID, 0, len(userGroups))
	for _, g := range userGroups {
		groupIDs = append(groupIDs, g.ID)
	}

	personalTxCount, err := s.repo.CountPersonalTransactions(userID)
	if err != nil {
		return FinancialReportResponse{}, err
	}

	groupTxCount, err := s.repo.CountGroupTransactions(groupIDs, userID)
	if err != nil {
		return FinancialReportResponse{}, err
	}

	availability := ReportAvailability{
		HasPersonalTransactions: personalTxCount > 0,
		HasGroupTransactions:    groupTxCount > 0,
		HasGroups:               len(userGroups) > 0,
	}

	includePersonal := !availability.HasGroups || availability.HasPersonalTransactions || !availability.HasGroupTransactions

	resp := FinancialReportResponse{
		Period:       buildReportPeriodFromBounds(personalStart, personalEnd, personalStartDay),
		Availability: availability,
		Groups:       make([]GroupReport, 0, len(userGroups)),
	}

	if includePersonal {
		personalReport, err := s.buildPersonalReport(userID, personalStart, personalEnd, personalStartDay, months)
		if err != nil {
			return FinancialReportResponse{}, err
		}
		resp.Personal = &personalReport
		resp.Period = personalReport.Period
	}

	for _, g := range userGroups {
		groupStartDay := common.NormalizePeriodStartDay(g.PeriodStartDay)
		groupStart, groupEnd, err := s.resolveScopeBounds(now, groupStartDay, opts)
		if err != nil {
			return FinancialReportResponse{}, err
		}
		groupReport, err := s.buildGroupReport(userID, g, groupStart, groupEnd, groupStartDay, months)
		if err != nil {
			return FinancialReportResponse{}, err
		}
		resp.Groups = append(resp.Groups, groupReport)
	}

	if resp.Personal == nil && len(resp.Groups) > 0 {
		resp.Period = resp.Groups[0].Period
	}

	return resp, nil
}

func (s *service) buildPersonalReport(
	userID uuid.UUID,
	startDate, endDate time.Time,
	startDay int,
	months int,
) (PersonalReport, error) {
	inclusiveEnd := endDate.AddDate(0, 0, -1)
	if inclusiveEnd.Before(startDate) {
		inclusiveEnd = startDate
	}
	trendWindows := common.BuildPeriodSeriesJakarta(inclusiveEnd, startDay, months)
	trendRangeStart := trendWindows[0].Start
	trendRangeEnd := trendWindows[len(trendWindows)-1].EndExclusive

	accs, err := s.repo.GetPersonalAccounts(userID)
	if err != nil {
		return PersonalReport{}, err
	}
	txs, err := s.repo.GetPersonalTransactions(userID, startDate, endDate)
	if err != nil {
		return PersonalReport{}, err
	}
	metrics, err := s.repo.GetPersonalTrendMetrics(userID, trendRangeStart, trendRangeEnd)
	if err != nil {
		return PersonalReport{}, err
	}

	summary, expenseCats, incomeCats, accountItems := aggregateScopedReport(accs, txs)

	// Filter out transfer transactions from the response list
	filteredTxs := make([]transactions.Transactions, 0, len(txs))
	for _, tx := range txs {
		if !tx.IsTransfer {
			filteredTxs = append(filteredTxs, tx)
		}
	}

	return PersonalReport{
		Period:            buildReportPeriodFromBounds(startDate, endDate, startDay),
		Summary:           summary,
		MonthlyTrend:      buildMonthlyTrendByWindows(trendWindows, metrics),
		ExpenseByCategory: expenseCats,
		IncomeByCategory:  incomeCats,
		Accounts:          accountItems,
		Transactions:      transactions.FormatTransactionResponses(filteredTxs),
	}, nil
}

func (s *service) buildGroupReport(
	userID uuid.UUID,
	g groups.Group,
	startDate, endDate time.Time,
	startDay int,
	months int,
) (GroupReport, error) {
	inclusiveEnd := endDate.AddDate(0, 0, -1)
	if inclusiveEnd.Before(startDate) {
		inclusiveEnd = startDate
	}
	trendWindows := common.BuildPeriodSeriesJakarta(inclusiveEnd, startDay, months)
	trendRangeStart := trendWindows[0].Start
	trendRangeEnd := trendWindows[len(trendWindows)-1].EndExclusive

	rawAccs, err := s.repo.GetGroupAccounts(g.ID, userID)
	if err != nil {
		return GroupReport{}, err
	}
	accs := filterVisibleGroupAccounts(rawAccs, userID)

	rawTxs, err := s.repo.GetGroupTransactions(g.ID, userID, startDate, endDate)
	if err != nil {
		return GroupReport{}, err
	}
	txs := filterVisibleGroupTransactions(rawTxs, userID)

	metrics, err := s.repo.GetGroupTrendMetrics(g.ID, userID, trendRangeStart, trendRangeEnd)
	if err != nil {
		return GroupReport{}, err
	}

	summary, expenseCats, incomeCats, accountItems := aggregateScopedReport(accs, txs)

	myRole := "member"
	for _, m := range g.GroupMembers {
		if m.UserID == userID {
			myRole = m.Role
			break
		}
	}

	// Filter out transfer transactions from the response list
	filteredTxs := make([]transactions.Transactions, 0, len(txs))
	for _, tx := range txs {
		if !tx.IsTransfer {
			filteredTxs = append(filteredTxs, tx)
		}
	}

	return GroupReport{
		GroupID:           g.ID.String(),
		GroupName:         g.Name,
		GroupType:         g.Type,
		Role:              myRole,
		MemberCount:       len(g.GroupMembers),
		Period:            buildReportPeriodFromBounds(startDate, endDate, startDay),
		Summary:           summary,
		MonthlyTrend:      buildMonthlyTrendByWindows(trendWindows, metrics),
		ExpenseByCategory: expenseCats,
		IncomeByCategory:  incomeCats,
		Accounts:          accountItems,
		MemberBreakdown:   buildMemberBreakdown(g, txs),
		Transactions:      transactions.FormatTransactionResponses(filteredTxs),
	}, nil
}

// filterVisibleGroupAccounts adalah defense-in-depth agar akun grup non-shared milik anggota lain tidak bocor.
func filterVisibleGroupAccounts(accs []accounts.Account, userID uuid.UUID) []accounts.Account {
	visible := make([]accounts.Account, 0, len(accs))
	for _, a := range accs {
		if a.Scope == "group" && !a.IsShared && a.OwnerUserID != uuid.Nil && a.OwnerUserID != userID {
			continue
		}
		visible = append(visible, a)
	}
	return visible
}

// filterVisibleGroupTransactions adalah defense-in-depth agar transaksi pada akun grup non-shared milik anggota lain tidak bocor.
func filterVisibleGroupTransactions(txs []transactions.Transactions, userID uuid.UUID) []transactions.Transactions {
	visible := make([]transactions.Transactions, 0, len(txs))
	for _, tx := range txs {
		hidden := false
		for _, line := range tx.TransactionLines {
			if line.Accounts.ID != uuid.Nil &&
				line.Accounts.Scope == "group" &&
				!line.Accounts.IsShared &&
				line.Accounts.OwnerUserID != uuid.Nil &&
				line.Accounts.OwnerUserID != userID {
				hidden = true
				break
			}
		}
		if !hidden {
			visible = append(visible, tx)
		}
	}
	return visible
}

func aggregateScopedReport(
	accs []accounts.Account,
	txs []transactions.Transactions,
) (ReportSummary, []CategoryBreakdownItem, []CategoryBreakdownItem, []AccountReportItem) {
	currency := defaultCurrency
	var totalBalance float64
	if len(accs) > 0 && accs[0].Currency != "" {
		currency = accs[0].Currency
	}
	for _, a := range accs {
		if a.Currency == "" || a.Currency == currency {
			totalBalance += a.Balance
		}
	}

	var totalIncome, totalExpense float64
	var txCount int64

	expenseByCat := make(map[uuid.UUID]*CategoryBreakdownItem)
	incomeByCat := make(map[uuid.UUID]*CategoryBreakdownItem)
	accIncome := make(map[uuid.UUID]float64)
	accExpense := make(map[uuid.UUID]float64)

	for _, tx := range txs {
		if tx.IsTransfer {
			continue
		}
		amt := math.Abs(tx.TotalAmount)
		txCount++

		catID := tx.CategoryID
		if catID == uuid.Nil {
			catID = tx.Category.ID
		}
		catName := tx.Category.Name
		if catName == "" {
			catName = "Lainnya"
		}
		catColor := defaultColorHex
		if tx.Category.Color != nil && *tx.Category.Color != "" {
			catColor = *tx.Category.Color
		}
		catIcon := tx.Category.Icon
		if catIcon == "" {
			catIcon = defaultIconName
		}

		switch tx.Type {
		case "income":
			totalIncome += amt
			entry, ok := incomeByCat[catID]
			if !ok {
				entry = &CategoryBreakdownItem{
					CategoryID: catID.String(),
					Name:       catName,
					Type:       "income",
					Color:      catColor,
					Icon:       catIcon,
				}
				incomeByCat[catID] = entry
			}
			entry.Amount += amt
			entry.TransactionCount++
			for _, line := range tx.TransactionLines {
				lineAmt := line.Credit
				if lineAmt <= 0 {
					lineAmt = amt
				}
				accIncome[line.AccountID] += lineAmt
			}
		case "expense":
			totalExpense += amt
			entry, ok := expenseByCat[catID]
			if !ok {
				entry = &CategoryBreakdownItem{
					CategoryID: catID.String(),
					Name:       catName,
					Type:       "expense",
					Color:      catColor,
					Icon:       catIcon,
				}
				expenseByCat[catID] = entry
			}
			entry.Amount += amt
			entry.TransactionCount++
			for _, line := range tx.TransactionLines {
				lineAmt := line.Debit
				if lineAmt <= 0 {
					lineAmt = amt
				}
				accExpense[line.AccountID] += lineAmt
			}
		}
	}

	netCashflow := totalIncome - totalExpense
	savingRate := 0.0
	if totalIncome > 0 {
		savingRate = roundOneDecimal((netCashflow / totalIncome) * 100)
	}

	summary := ReportSummary{
		TotalIncome:      totalIncome,
		TotalExpense:     totalExpense,
		NetCashflow:      netCashflow,
		SavingRate:       savingRate,
		TransactionCount: txCount,
		TotalBalance:     totalBalance,
		Currency:         currency,
		AccountCount:     len(accs),
	}

	expenseList := finalizeCategoryBreakdown(expenseByCat, totalExpense)
	incomeList := finalizeCategoryBreakdown(incomeByCat, totalIncome)

	accountItems := make([]AccountReportItem, 0, len(accs))
	for _, a := range accs {
		cur := a.Currency
		if cur == "" {
			cur = defaultCurrency
		}
		accountItems = append(accountItems, AccountReportItem{
			ID:       a.ID.String(),
			Name:     a.Name,
			Type:     a.Type,
			Currency: cur,
			Balance:  a.Balance,
			Income:   accIncome[a.ID],
			Expense:  accExpense[a.ID],
		})
	}

	return summary, expenseList, incomeList, accountItems
}

func finalizeCategoryBreakdown(byCat map[uuid.UUID]*CategoryBreakdownItem, total float64) []CategoryBreakdownItem {
	list := make([]CategoryBreakdownItem, 0, len(byCat))
	for _, item := range byCat {
		if total > 0 {
			item.Percentage = roundOneDecimal((item.Amount / total) * 100)
		}
		list = append(list, *item)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Amount != list[j].Amount {
			return list[i].Amount > list[j].Amount
		}
		return list[i].Name < list[j].Name
	})
	return list
}

func buildMemberBreakdown(g groups.Group, txs []transactions.Transactions) []MemberBreakdownItem {
	byUser := make(map[uuid.UUID]*MemberBreakdownItem, len(g.GroupMembers))
	for _, m := range g.GroupMembers {
		name := m.UserName
		if name == "" {
			name = m.UserEmail
		}
		if name == "" {
			name = "Anggota"
		}
		byUser[m.UserID] = &MemberBreakdownItem{
			UserID: m.UserID.String(),
			Name:   name,
			Email:  m.UserEmail,
			Role:   m.Role,
		}
	}

	for _, tx := range txs {
		if tx.IsTransfer {
			continue
		}
		entry, ok := byUser[tx.CreatedByUserID]
		if !ok {
			entry = &MemberBreakdownItem{
				UserID: tx.CreatedByUserID.String(),
				Name:   "Mantan Anggota",
				Role:   "member",
			}
			byUser[tx.CreatedByUserID] = entry
		}
		amt := math.Abs(tx.TotalAmount)
		entry.TransactionCount++
		switch tx.Type {
		case "income":
			entry.TotalIncome += amt
		case "expense":
			entry.TotalExpense += amt
		}
	}

	list := make([]MemberBreakdownItem, 0, len(byUser))
	for _, item := range byUser {
		item.NetContribution = item.TotalIncome - item.TotalExpense
		list = append(list, *item)
	}
	sort.Slice(list, func(i, j int) bool {
		volI := list[i].TotalIncome + list[i].TotalExpense
		volJ := list[j].TotalIncome + list[j].TotalExpense
		if volI != volJ {
			return volI > volJ
		}
		return list[i].Name < list[j].Name
	})
	return list
}

func buildMonthlyTrendByWindows(windows []common.PeriodWindow, rows []TrendMetricRow) []MonthlyTrendPoint {
	points := make([]MonthlyTrendPoint, len(windows))
	for i, w := range windows {
		points[i] = MonthlyTrendPoint{
			Year:      w.Year,
			Month:     w.Month,
			Label:     w.Label,
			StartDate: w.Start.Format("2006-01-02"),
			EndDate:   w.InclusiveEnd.Format("2006-01-02"),
		}
	}
	if len(windows) == 0 {
		return points
	}
	loc := windows[0].Start.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		for i, w := range windows {
			if !d.Before(w.Start) && d.Before(w.EndExclusive) {
				switch row.Type {
				case "income":
					points[i].Income += math.Abs(row.TotalAmount)
				case "expense":
					points[i].Expense += math.Abs(row.TotalAmount)
				}
				break
			}
		}
	}
	for i := range points {
		points[i].Net = points[i].Income - points[i].Expense
	}
	return points
}

func buildReportPeriodFromBounds(start, endExclusive time.Time, startDay int) ReportPeriod {
	info := common.BuildPeriodInfo(start, endExclusive, startDay)
	return ReportPeriod{
		StartDate: info.StartDate,
		EndDate:   info.EndDate,
		Label:     info.Label,
		StartDay:  info.StartDay,
	}
}

func buildMonthlyTrend(anchorMonthStart time.Time, months int, rows []TrendMetricRow) []MonthlyTrendPoint {
	rangeStart := anchorMonthStart.AddDate(0, -(months - 1), 0)
	points := make([]MonthlyTrendPoint, months)
	indexByKey := make(map[int]int, months)

	for i := 0; i < months; i++ {
		bucket := rangeStart.AddDate(0, i, 0)
		key := bucket.Year()*100 + int(bucket.Month())
		points[i] = MonthlyTrendPoint{
			Year:  bucket.Year(),
			Month: int(bucket.Month()),
			Label: monthShortID(bucket.Month()),
		}
		indexByKey[key] = i
	}

	loc := anchorMonthStart.Location()
	for _, row := range rows {
		d := row.Date.In(loc)
		key := d.Year()*100 + int(d.Month())
		idx, ok := indexByKey[key]
		if !ok {
			continue
		}
		switch row.Type {
		case "income":
			points[idx].Income += math.Abs(row.TotalAmount)
		case "expense":
			points[idx].Expense += math.Abs(row.TotalAmount)
		}
	}

	for i := range points {
		points[i].Net = points[i].Income - points[i].Expense
	}
	return points
}

func buildReportPeriod(startInLoc, inclusiveEnd time.Time) ReportPeriod {
	monthStart, nextMonthStart := common.MonthBoundsJakarta(startInLoc)
	lastDayOfStartMonth := nextMonthStart.AddDate(0, 0, -1)

	label := ""
	if sameCalendarDay(startInLoc, monthStart) && sameCalendarDay(inclusiveEnd, lastDayOfStartMonth) {
		label = fmt.Sprintf("%s %d", monthFullID(startInLoc.Month()), startInLoc.Year())
	} else if sameCalendarDay(startInLoc, inclusiveEnd) {
		label = fmt.Sprintf("%02d %s %d", startInLoc.Day(), monthShortID(startInLoc.Month()), startInLoc.Year())
	} else {
		label = fmt.Sprintf(
			"%02d %s %d - %02d %s %d",
			startInLoc.Day(), monthShortID(startInLoc.Month()), startInLoc.Year(),
			inclusiveEnd.Day(), monthShortID(inclusiveEnd.Month()), inclusiveEnd.Year(),
		)
	}

	return ReportPeriod{
		StartDate: startInLoc.Format("2006-01-02"),
		EndDate:   inclusiveEnd.Format("2006-01-02"),
		Label:     label,
	}
}

func sameCalendarDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func clampMonths(months int) int {
	if months <= 0 {
		return defaultTrendMonths
	}
	if months > maxTrendMonths {
		return maxTrendMonths
	}
	return months
}

func roundOneDecimal(val float64) float64 {
	return math.Round(val*10) / 10
}

func monthShortID(m time.Month) string {
	labels := [...]string{
		"Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
	}
	idx := int(m) - 1
	if idx < 0 || idx >= len(labels) {
		return m.String()
	}
	return labels[idx]
}

func monthFullID(m time.Month) string {
	labels := [...]string{
		"Januari", "Februari", "Maret", "April", "Mei", "Juni",
		"Juli", "Agustus", "September", "Oktober", "November", "Desember",
	}
	idx := int(m) - 1
	if idx < 0 || idx >= len(labels) {
		return m.String()
	}
	return labels[idx]
}
