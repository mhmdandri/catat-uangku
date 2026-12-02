package handler

import (
	"catatan-keuangan/modules/dashboard"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type dashboardHandler struct {
	dashboardService dashboard.Service
}

func NewDashboardHandler(dashboardService dashboard.Service) *dashboardHandler {
	return &dashboardHandler{dashboardService: dashboardService}
}

// GetSummary godoc
// @Summary Ringkasan analitik dashboard user
// @Tags Dashboard
// @Security BearerAuth
// @Produce json
// @Param months query int false "Jumlah bulan riwayat arus kas (1-12, default 6)"
// @Success 200 {object} DashboardSummaryDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Router /dashboard/summary [get]
func (h *dashboardHandler) GetSummary(c *gin.Context) {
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

	summary, err := h.dashboardService.GetSummary(userID, months)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Gagal memuat ringkasan dashboard"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": summary})
}
