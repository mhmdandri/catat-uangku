package handler

import (
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type categoryHandler struct {
	categoryService categories.Service
}

func NewCategory(categoryService categories.Service) *categoryHandler {
	return &categoryHandler{categoryService}
}

// CreateCategoryHandler godoc
// @Summary Buat kategori
// @Tags Categories
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body categories.CategoryRequest true "Data kategori"
// @Success 201 {object} CategoryDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /category [post]
func (h *categoryHandler) CreateCategoryHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var categoryRequest categories.CategoryRequest
	if err := c.ShouldBindJSON(&categoryRequest); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"errors": formatValidationError(err),
		})
		return
	}
	NewCategory, err := h.categoryService.Create(userID, categoryRequest)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	categoryResponse := categories.FormatCategoryResponse(NewCategory)
	c.JSON(http.StatusCreated, gin.H{
		"data": categoryResponse,
	})
}

// GetAllCategoriesHandler godoc
// @Summary Daftar kategori
// @Tags Categories
// @Security BearerAuth
// @Produce json
// @Success 200 {object} CategoriesDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /categories [get]
func (h *categoryHandler) GetAllCategoriesHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var groupID *uuid.UUID
	if rawGroupID := strings.TrimSpace(c.Query("group_id")); rawGroupID != "" {
		parsed, err := uuid.Parse(rawGroupID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
			return
		}
		groupID = &parsed
	}
	categoriesData, err := h.categoryService.GetAllCategories(userID, groupID)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	categoryResponses := categories.FormatCategoryResponses(categoriesData)
	c.JSON(http.StatusOK, gin.H{
		"data": categoryResponses,
	})
}

// DeleteCategoryHandler godoc
// @Summary Hapus kategori
// @Tags Categories
// @Security BearerAuth
// @Produce json
// @Param id path string true "Category ID"
// @Param group_id query string false "Group ID"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /categories/{id} [delete]
func (h *categoryHandler) DeleteCategoryHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	var groupID *uuid.UUID
	if rawGroupID := strings.TrimSpace(c.Query("group_id")); rawGroupID != "" {
		parsed, err := uuid.Parse(rawGroupID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
			return
		}
		groupID = &parsed
	}
	_, err = h.categoryService.Delete(userID, id, groupID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Kategori tidak ditemukan"})
			return
		}
		if errors.Is(err, categories.ErrDefaultCategory) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, categories.ErrTransactionExists) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal menghapus kategori",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Berhasil menghapus kategori",
	})
}
