package handler

import (
	"catatan-keuangan/modules/reports"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type reportHandler struct {
	reportService reports.Service
}

func NewReportHandler(reportService reports.Service) *reportHandler {
	return &reportHandler{reportService: reportService}
}

// GetFinancialReport godoc
// @Summary Laporan keuangan pribadi dan per grup
// @Tags Reports
// @Security BearerAuth
// @Produce json
// @Param start_date query string false "Tanggal mulai (YYYY-MM-DD)"
// @Param end_date query string false "Tanggal akhir (YYYY-MM-DD)"
// @Param preset query string false "Preset periode (this_period, last_period, last_3_periods, this_year)"
// @Param period_offset query int false "Pergeseran siklus periode (default 0, mis. -1 untuk periode sebelumnya)"
// @Param months query int false "Jumlah bulan tren arus kas (1-12, default 6)"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Router /reports/financial [get]
func (h *reportHandler) GetFinancialReport(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	months := 6
	if rawMonths := c.Query("months"); rawMonths != "" {
		parsed, err := strconv.Atoi(rawMonths)
		if err != nil || parsed <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "parameter months harus berupa angka positif"})
			return
		}
		months = parsed
	}

	opts := reports.ReportQueryOptions{
		Months: months,
	}

	hasExplicitDates := strings.TrimSpace(c.Query("start_date")) != "" || strings.TrimSpace(c.Query("end_date")) != ""
	if hasExplicitDates {
		startDate, endDate, err := parseDateRange(c)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		opts.StartDate = &startDate
		opts.EndDate = &endDate
	} else {
		opts.Preset = strings.TrimSpace(strings.ToLower(c.Query("preset")))
		offset, err := parsePeriodOffset(c)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		opts.PeriodOffset = offset
	}

	report, err := h.reportService.GetFinancialReportWithOptions(userID, opts)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": report})
}
