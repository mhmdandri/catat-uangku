package common

import (
	"testing"
	"time"
)

func TestMonthBoundsJakartaConsistentAcrossLocalTimezones(t *testing.T) {
	prevLocal := time.Local
	t.Cleanup(func() { time.Local = prevLocal })

	// 2026-12-31 18:00 UTC == 2027-01-01 01:00 Asia/Jakarta
	ref := time.Date(2026, time.December, 31, 18, 0, 0, 0, time.UTC)

	time.Local = time.UTC
	startUTC, endUTC := MonthBoundsJakarta(ref)

	time.Local = time.FixedZone("Asia/Jakarta", 7*3600)
	startJKT, endJKT := MonthBoundsJakarta(ref)

	wantStart := time.Date(2027, time.January, 1, 0, 0, 0, 0, JakartaLocation())
	wantEnd := time.Date(2027, time.February, 1, 0, 0, 0, 0, JakartaLocation())

	if !startUTC.Equal(wantStart) || !endUTC.Equal(wantEnd) {
		t.Fatalf("expected [%s, %s), got [%s, %s)", wantStart, wantEnd, startUTC, endUTC)
	}
	if !startUTC.Equal(startJKT) || !endUTC.Equal(endJKT) {
		t.Fatalf("bounds differed between UTC and Jakarta local: %v vs %v", startUTC, startJKT)
	}
}
