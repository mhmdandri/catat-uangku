package handler

import (
	splitbills "catatan-keuangan/modules/split_bills"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type splitBillHandler struct {
	service splitbills.Service
}

func NewSplitBillHandler(service splitbills.Service) *splitBillHandler {
	return &splitBillHandler{service: service}
}

func (h *splitBillHandler) Create(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var req splitbills.CreateSplitBillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data split bill tidak valid"})
		return
	}
	res, err := h.service.Create(userID, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": res})
}

func (h *splitBillHandler) List(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	status := c.Query("status")
	res, err := h.service.List(userID, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat daftar split bill"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *splitBillHandler) Summary(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	res, err := h.service.Summary(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat ringkasan split bill"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *splitBillHandler) GetByID(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	billID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID split bill tidak valid"})
		return
	}
	res, err := h.service.GetByID(userID, billID)
	if err != nil {
		if errors.Is(err, splitbills.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat split bill"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *splitBillHandler) SettleShare(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	shareID, err := uuid.Parse(c.Param("share_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID peserta tidak valid"})
		return
	}
	var req splitbills.SettleShareRequest
	_ = c.ShouldBindJSON(&req)

	res, err := h.service.SettleShare(userID, shareID, req)
	if err != nil {
		if errors.Is(err, splitbills.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, splitbills.ErrAlreadySettled) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *splitBillHandler) Delete(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	billID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID split bill tidak valid"})
		return
	}
	if err := h.service.Delete(userID, billID); err != nil {
		if errors.Is(err, splitbills.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menghapus split bill"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Split bill berhasil dihapus"})
}
