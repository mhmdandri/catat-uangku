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
		switch {
		case errors.Is(err, assistant.ErrEmptyMessage), errors.Is(err, assistant.ErrMessageTooLong), errors.Is(err, assistant.ErrOCRMessageTooLong):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, assistant.ErrRateLimited):
			c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusBadGateway, gin.H{"error": "Nata sedang istirahat sebentar. Coba kirim lagi ya."})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": resp})
}

// Suggestions godoc
// @Summary Daftar saran pertanyaan awal untuk Nata AI
// @Tags Assistant
// @Produce json
// @Success 200 {object} map[string]any
// @Failure 401 {object} ErrorResponse
// @Security BearerAuth
// @Router /assistant/suggestions [get]
func (h *assistantHandler) Suggestions(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	prompts, err := h.service.Suggestions(c.Request.Context(), userID)
	if err != nil || len(prompts) == 0 {
		prompts = assistant.DefaultStarterPrompts()
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"prompts": prompts}})
}
