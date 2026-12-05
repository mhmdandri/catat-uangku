package common

import (
	"sync"
	"time"
	_ "time/tzdata"
)

var (
	jakartaOnce sync.Once
	jakartaLoc  *time.Location
)

// JakartaLocation returns the cached Asia/Jakarta *time.Location, falling back to fixed UTC+7 if unavailable.
func JakartaLocation() *time.Location {
	jakartaOnce.Do(func() {
		loc, err := time.LoadLocation("Asia/Jakarta")
		if err != nil || loc == nil {
			loc = time.FixedZone("Asia/Jakarta", 7*3600)
		}
		jakartaLoc = loc
	})
	return jakartaLoc
}

// MonthBoundsJakarta returns [monthStart, nextMonthStart) in Asia/Jakarta for the month containing ref.
func MonthBoundsJakarta(ref time.Time) (time.Time, time.Time) {
	loc := JakartaLocation()
	inLoc := ref.In(loc)
	start := time.Date(inLoc.Year(), inLoc.Month(), 1, 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 1, 0)
}
