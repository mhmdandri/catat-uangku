package handler

import (
	"catatan-keuangan/modules/notifications"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type notificationHandler struct {
	service notifications.Service
}

func NewNotificationHandler(service notifications.Service) *notificationHandler {
	return &notificationHandler{service: service}
}

func (h *notificationHandler) GetNotificationsHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "15"))
	unreadOnly := c.Query("unread_only") == "true" || c.Query("unread_only") == "1"

	result, err := h.service.List(userID, unreadOnly, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat notifikasi"})
		return
	}

	c.JSON(http.StatusOK, result)
}

func (h *notificationHandler) GetUnreadCountHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	count, err := h.service.GetUnreadCount(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal memuat jumlah notifikasi belum dibaca"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"unread_count": count})
}

func (h *notificationHandler) MarkAsReadHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id notifikasi tidak valid"})
		return
	}

	updated, err := h.service.MarkAsRead(userID, id)
	if err != nil {
		if errors.Is(err, notifications.ErrNotificationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Notifikasi tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menandai notifikasi sudah dibaca"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (h *notificationHandler) MarkAllAsReadHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	updatedCount, err := h.service.MarkAllAsRead(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menandai semua notifikasi sudah dibaca"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":       "Semua notifikasi ditandai sudah dibaca",
		"updated_count": updatedCount,
		"unread_count":  0,
	})
}

func (h *notificationHandler) DeleteNotificationHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id notifikasi tidak valid"})
		return
	}

	if err := h.service.Delete(userID, id); err != nil {
		if errors.Is(err, notifications.ErrNotificationNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Notifikasi tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menghapus notifikasi"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Notifikasi berhasil dihapus"})
}
