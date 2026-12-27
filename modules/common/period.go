package common

import (
	"errors"
	"fmt"
	"time"
)

var ErrInvalidPeriodStartDay = errors.New("tanggal mulai periode harus antara 1 sampai 31")

type PeriodInfo struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Label     string `json:"label"`
	StartDay  int    `json:"start_day"`
}

type PeriodWindow struct {
	Start        time.Time
	EndExclusive time.Time
	InclusiveEnd time.Time
	Year         int
	Month        int
	Label        string
}

func NormalizePeriodStartDay(day int) int {
	if day < 1 || day > 31 {
		return 1
	}
	return day
}

func ValidatePeriodStartDay(day int) error {
	if day < 1 || day > 31 {
		return ErrInvalidPeriodStartDay
	}
	return nil
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func shiftYearMonth(year int, month time.Month, deltaMonths int) (int, time.Month) {
	total := year*12 + int(month-1) + deltaMonths
	y := total / 12
	m := total % 12
	if m < 0 {
		m += 12
		y--
	}
	return y, time.Month(m + 1)
}

func clampedCycleStart(year int, month time.Month, startDay int, loc *time.Location) time.Time {
	day := NormalizePeriodStartDay(startDay)
	maxDay := daysInMonth(year, month)
	if day > maxDay {
		day = maxDay
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

// PeriodBoundsJakarta returns [start, endExclusive) in Asia/Jakarta for the monthly cycle
// starting on startDay (1..31) that contains ref.
func PeriodBoundsJakarta(ref time.Time, startDay int) (time.Time, time.Time) {
	day := NormalizePeriodStartDay(startDay)
	if day == 1 {
		return MonthBoundsJakarta(ref)
	}
	loc := JakartaLocation()
	inLoc := ref.In(loc)
	y, m := inLoc.Year(), inLoc.Month()

	anchor := clampedCycleStart(y, m, day, loc)
	if inLoc.Before(anchor) {
		py, pm := shiftYearMonth(y, m, -1)
		start := clampedCycleStart(py, pm, day, loc)
		return start, anchor
	}
	ny, nm := shiftYearMonth(y, m, 1)
	endExclusive := clampedCycleStart(ny, nm, day, loc)
	return anchor, endExclusive
}

// ShiftedPeriodBoundsJakarta shifts the cycle containing ref by offset cycles
// (e.g. offset=0 is current period, offset=-1 is previous period, offset=+1 is next period).
func ShiftedPeriodBoundsJakarta(ref time.Time, startDay int, offset int) (time.Time, time.Time) {
	day := NormalizePeriodStartDay(startDay)
	baseStart, _ := PeriodBoundsJakarta(ref, day)
	loc := JakartaLocation()
	sy, sm := shiftYearMonth(baseStart.Year(), baseStart.Month(), offset)
	ny, nm := shiftYearMonth(sy, sm, 1)
	start := clampedCycleStart(sy, sm, day, loc)
	endExclusive := clampedCycleStart(ny, nm, day, loc)
	return start, endExclusive
}

// BuildPeriodSeriesJakarta returns count consecutive period windows ending at the period containing anchorRef.
func BuildPeriodSeriesJakarta(anchorRef time.Time, startDay int, count int) []PeriodWindow {
	if count <= 0 {
		return nil
	}
	day := NormalizePeriodStartDay(startDay)
	windows := make([]PeriodWindow, count)
	for i := 0; i < count; i++ {
		offset := i - (count - 1)
		start, endExclusive := ShiftedPeriodBoundsJakarta(anchorRef, day, offset)
		inclusiveEnd := endExclusive.AddDate(0, 0, -1)
		if inclusiveEnd.Before(start) {
			inclusiveEnd = start
		}

		year := start.Year()
		month := int(start.Month())
		label := MonthShortID(start.Month())
		if day > 1 && (start.Month() != inclusiveEnd.Month() || start.Year() != inclusiveEnd.Year()) {
			year = inclusiveEnd.Year()
			month = int(inclusiveEnd.Month())
			label = fmt.Sprintf("%s-%s", MonthShortID(start.Month()), MonthShortID(inclusiveEnd.Month()))
		}

		windows[i] = PeriodWindow{
			Start:        start,
			EndExclusive: endExclusive,
			InclusiveEnd: inclusiveEnd,
			Year:         year,
			Month:        month,
			Label:        label,
		}
	}
	return windows
}

// PresetPeriodBoundsJakarta resolves named presets relative to now and startDay.
func PresetPeriodBoundsJakarta(now time.Time, startDay int, preset string, offset int) (time.Time, time.Time, error) {
	day := NormalizePeriodStartDay(startDay)
	switch preset {
	case "", "this_period", "this_month":
		start, end := ShiftedPeriodBoundsJakarta(now, day, offset)
		return start, end, nil
	case "last_period", "last_month":
		start, end := ShiftedPeriodBoundsJakarta(now, day, -1+offset)
		return start, end, nil
	case "last_3_periods", "last_3_months":
		start, _ := ShiftedPeriodBoundsJakarta(now, day, -2+offset)
		_, end := ShiftedPeriodBoundsJakarta(now, day, offset)
		return start, end, nil
	case "this_year":
		loc := JakartaLocation()
		inLoc := now.In(loc)
		year := inLoc.Year() + offset
		start := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
		end := time.Date(year+1, time.January, 1, 0, 0, 0, 0, loc)
		return start, end, nil
	default:
		return time.Time{}, time.Time{}, errors.New("preset periode tidak valid")
	}
}

func BuildPeriodInfo(start, endExclusive time.Time, startDay int) PeriodInfo {
	loc := JakartaLocation()
	startInLoc := start.In(loc)
	inclusiveEnd := endExclusive.In(loc).AddDate(0, 0, -1)
	if inclusiveEnd.Before(startInLoc) {
		inclusiveEnd = startInLoc
	}
	return PeriodInfo{
		StartDate: startInLoc.Format("2006-01-02"),
		EndDate:   inclusiveEnd.Format("2006-01-02"),
		Label:     FormatPeriodLabel(startInLoc, inclusiveEnd),
		StartDay:  NormalizePeriodStartDay(startDay),
	}
}

func FormatPeriodLabel(startInLoc, inclusiveEnd time.Time) string {
	monthStart, nextMonthStart := MonthBoundsJakarta(startInLoc)
	lastDayOfStartMonth := nextMonthStart.AddDate(0, 0, -1)

	if sameDay(startInLoc, monthStart) && sameDay(inclusiveEnd, lastDayOfStartMonth) {
		return fmt.Sprintf("%s %d", MonthFullID(startInLoc.Month()), startInLoc.Year())
	}
	if sameDay(startInLoc, inclusiveEnd) {
		return fmt.Sprintf("%02d %s %d", startInLoc.Day(), MonthShortID(startInLoc.Month()), startInLoc.Year())
	}
	return fmt.Sprintf(
		"%02d %s %d - %02d %s %d",
		startInLoc.Day(), MonthShortID(startInLoc.Month()), startInLoc.Year(),
		inclusiveEnd.Day(), MonthShortID(inclusiveEnd.Month()), inclusiveEnd.Year(),
	)
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func MonthShortID(m time.Month) string {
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

func MonthFullID(m time.Month) string {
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
