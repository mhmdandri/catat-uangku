package handler

import (
	"catatan-keuangan/modules/assistant"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type assistantHandler struct {
	service assistant.Service
}

func NewAssistantHandler(service assistant.Service) *assistantHandler {
	return &assistantHandler{service: service}
}

func (h *assistantHandler) Chat(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	var req assistant.ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pesan tidak valid"})
		return
	}

	resp, err := h.service.Chat(c.Request.Context(), userID, req)
	if err != nil {
		if errors.Is(err, assistant.ErrRateLimited) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "Nata sedang istirahat sebentar. Coba kirim lagi ya."})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": resp})
}
