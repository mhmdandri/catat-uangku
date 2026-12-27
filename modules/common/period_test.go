package common

import (
	"testing"
	"time"
)

func TestPeriodBoundsJakartaCustomStartDay(t *testing.T) {
	loc := JakartaLocation()

	t.Run("start day 1 matches calendar month", func(t *testing.T) {
		ref := time.Date(2026, time.December, 27, 15, 0, 0, 0, loc)
		start, end := PeriodBoundsJakarta(ref, 1)
		wantStart := time.Date(2026, time.December, 1, 0, 0, 0, 0, loc)
		wantEnd := time.Date(2027, time.January, 1, 0, 0, 0, 0, loc)
		if !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
		}
		info := BuildPeriodInfo(start, end, 1)
		if info.Label != "Desember 2026" || info.StartDate != "2026-12-01" || info.EndDate != "2026-12-31" {
			t.Fatalf("unexpected period info: %+v", info)
		}
	})

	t.Run("start day 26 on Dec 27 gives 26 Dec 2026 - 25 Jan 2027", func(t *testing.T) {
		ref := time.Date(2026, time.December, 27, 10, 0, 0, 0, loc)
		start, end := PeriodBoundsJakarta(ref, 26)
		wantStart := time.Date(2026, time.December, 26, 0, 0, 0, 0, loc)
		wantEnd := time.Date(2027, time.January, 26, 0, 0, 0, 0, loc)
		if !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
		}
		info := BuildPeriodInfo(start, end, 26)
		if info.StartDate != "2026-12-26" || info.EndDate != "2027-01-25" || info.Label != "26 Des 2026 - 25 Jan 2027" {
			t.Fatalf("unexpected period info: %+v", info)
		}
	})

	t.Run("start day 26 on Jan 10 also gives 26 Dec 2026 - 25 Jan 2027", func(t *testing.T) {
		ref := time.Date(2027, time.January, 10, 8, 30, 0, 0, loc)
		start, end := PeriodBoundsJakarta(ref, 26)
		wantStart := time.Date(2026, time.December, 26, 0, 0, 0, 0, loc)
		wantEnd := time.Date(2027, time.January, 26, 0, 0, 0, 0, loc)
		if !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
		}
	})

	t.Run("start day 31 clamps cleanly across February without gap or overlap", func(t *testing.T) {
		ref := time.Date(2026, time.February, 15, 12, 0, 0, 0, loc)
		s0, e0 := ShiftedPeriodBoundsJakarta(ref, 31, 0)
		s1, e1 := ShiftedPeriodBoundsJakarta(ref, 31, 1)
		s2, e2 := ShiftedPeriodBoundsJakarta(ref, 31, 2)

		if s0.Format("2006-01-02") != "2026-01-31" || e0.Format("2006-01-02") != "2026-02-28" {
			t.Fatalf("unexpected cycle 0: [%s, %s)", s0, e0)
		}
		if !e0.Equal(s1) {
			t.Fatalf("gap/overlap between cycle 0 and 1: e0=%s s1=%s", e0, s1)
		}
		if s1.Format("2006-01-02") != "2026-02-28" || e1.Format("2006-01-02") != "2026-03-31" {
			t.Fatalf("unexpected cycle 1: [%s, %s)", s1, e1)
		}
		if !e1.Equal(s2) {
			t.Fatalf("gap/overlap between cycle 1 and 2: e1=%s s2=%s", e1, s2)
		}
		if s2.Format("2006-01-02") != "2026-03-31" || e2.Format("2006-01-02") != "2026-04-30" {
			t.Fatalf("unexpected cycle 2: [%s, %s)", s2, e2)
		}
	})

	t.Run("leap year February clamping with start day 30", func(t *testing.T) {
		ref := time.Date(2024, time.February, 29, 9, 0, 0, 0, loc)
		start, end := PeriodBoundsJakarta(ref, 30)
		if start.Format("2006-01-02") != "2024-02-29" || end.Format("2006-01-02") != "2024-03-30" {
			t.Fatalf("unexpected leap year bounds: [%s, %s)", start, end)
		}
	})
}

func TestBuildPeriodSeriesJakarta(t *testing.T) {
	loc := JakartaLocation()
	ref := time.Date(2026, time.December, 27, 10, 0, 0, 0, loc)

	series := BuildPeriodSeriesJakarta(ref, 26, 6)
	if len(series) != 6 {
		t.Fatalf("expected 6 windows, got %d", len(series))
	}
	wantLabels := []string{"Jul-Agu", "Agu-Sep", "Sep-Okt", "Okt-Nov", "Nov-Des", "Des-Jan"}
	for i, want := range wantLabels {
		if series[i].Label != want {
			t.Fatalf("series[%d].Label = %q, want %q", i, series[i].Label, want)
		}
		if i > 0 && !series[i-1].EndExclusive.Equal(series[i].Start) {
			t.Fatalf("series gap/overlap between %d and %d", i-1, i)
		}
	}
	if series[5].Start.Format("2006-01-02") != "2026-12-26" || series[5].InclusiveEnd.Format("2006-01-02") != "2027-01-25" {
		t.Fatalf("unexpected last window: %+v", series[5])
	}
}
