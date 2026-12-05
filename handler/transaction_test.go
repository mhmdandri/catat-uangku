package handler

import (
	"catatan-keuangan/modules/common"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestParseDateRangeUsesAsiaJakartaAcrossLocalTZ(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLocal := time.Local
	t.Cleanup(func() { time.Local = prevLocal })

	// 2026-03-31 18:00 UTC == 2026-04-01 01:00 WIB
	edgeNow := time.Date(2026, time.March, 31, 18, 0, 0, 0, time.UTC)

	for _, loc := range []*time.Location{time.UTC, common.JakartaLocation()} {
		time.Local = loc

		// 1. Default current-month boundary when start_date & end_date are empty
		cDefault, _ := gin.CreateTestContext(httptest.NewRecorder())
		cDefault.Request = httptest.NewRequest(http.MethodGet, "/transactions", nil)
		start, end, err := parseDateRangeAt(cDefault, edgeNow)
		if err != nil {
			t.Fatalf("parseDateRangeAt default failed in %s: %v", loc, err)
		}
		wantStart := time.Date(2026, time.March, 31, 17, 0, 0, 0, time.UTC) // 2026-04-01 00:00 WIB
		wantEnd := time.Date(2026, time.April, 30, 17, 0, 0, 0, time.UTC)   // 2026-05-01 00:00 WIB
		if !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("loc=%s default range=[%s,%s), want [%s,%s)", loc, start, end, wantStart, wantEnd)
		}

		// 2. Explicit YYYY-MM-DD filter parsed in Asia/Jakarta
		cFilter, _ := gin.CreateTestContext(httptest.NewRecorder())
		cFilter.Request = httptest.NewRequest(http.MethodGet, "/transactions?start_date=2026-04-01&end_date=2026-04-30", nil)
		fStart, fEnd, err := parseDateRangeAt(cFilter, edgeNow)
		if err != nil {
			t.Fatalf("parseDateRangeAt explicit failed in %s: %v", loc, err)
		}
		if !fStart.Equal(wantStart) || !fEnd.Equal(wantEnd) {
			t.Fatalf("loc=%s explicit range=[%s,%s), want [%s,%s)", loc, fStart, fEnd, wantStart, wantEnd)
		}
		if fStart.Location().String() != common.JakartaLocation().String() {
			t.Fatalf("expected Asia/Jakarta location, got %s", fStart.Location())
		}
	}
}
