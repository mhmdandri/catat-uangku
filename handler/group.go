package handler

import (
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/groups"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type groupHandler struct {
	groupService groups.Service
}

func NewGroupHandler(groupService groups.Service) *groupHandler {
	return &groupHandler{groupService}
}

// CreateGroupHandler godoc
// @Summary Buat group baru
// @Tags Groups
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body groups.GroupRequest true "Data group"
// @Success 201 {object} GroupDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /groups [post]
func (h *groupHandler) CreateGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var groupRequest groups.GroupRequest
	if err := c.ShouldBindJSON(&groupRequest); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Semua form wajib diisi",
		})
		return
	}
	newGroup, err := h.groupService.Create(userID, groupRequest)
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
	formatNewGroup := groups.FormatGroupResponse(newGroup)
	c.JSON(http.StatusCreated, gin.H{
		"data": formatNewGroup,
	})
}

// GetGroupByIDHandler godoc
// @Summary Detail group
// @Tags Groups
// @Security BearerAuth
// @Produce json
// @Param id path string true "Group ID"
// @Success 200 {object} GroupDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /groups/{id} [get]
func (h *groupHandler) GetGroupByIDHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "id tidak valid",
		})
		return
	}
	groupData, err := h.groupService.FindByID(userID, id)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Group tidak di temukan",
		})
		return
	}
	grouResponse := groups.FormatGroupResponse(groupData)
	c.JSON(http.StatusOK, gin.H{
		"data": grouResponse,
	})
}

// UpdateGroupHandler godoc
// @Summary Perbarui data group
// @Tags Groups
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param id path string true "Group ID"
// @Param request body groups.GroupUpdateRequest true "Data group"
// @Success 200 {object} GroupDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /groups/{id} [put]
func (h *groupHandler) UpdateGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	var req groups.GroupUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Semua form wajib diisi"})
		return
	}
	updated, err := h.groupService.Update(userID, id, req)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Group tidak ditemukan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": groups.FormatGroupResponse(updated)})
}

// DeleteGroupHandler godoc
// @Summary Hapus group
// @Tags Groups
// @Security BearerAuth
// @Produce json
// @Param id path string true "Group ID"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /groups/{id} [delete]
func (h *groupHandler) DeleteGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	if err := h.groupService.Delete(userID, id); err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "hanya owner yang dapat menghapus grup"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Group tidak ditemukan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Grup berhasil dihapus"})
}

// RemoveGroupMemberHandler godoc
// @Summary Keluar dari group atau keluarkan anggota
// @Tags Groups
// @Security BearerAuth
// @Produce json
// @Param id path string true "Group ID"
// @Param member_id path string true "Member User ID"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /groups/{id}/members/{member_id} [delete]
func (h *groupHandler) RemoveGroupMemberHandler(c *gin.Context) {
	requesterID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
		return
	}
	memberUserID, err := uuid.Parse(c.Param("member_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "member_id tidak valid"})
		return
	}
	if err := h.groupService.RemoveMember(requesterID, groupID, memberUserID); err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Anggota tidak ditemukan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Anggota berhasil dihapus dari grup"})
}

// GetGroupByUserID godoc
// @Summary Group yang dimiliki user
// @Tags Groups
// @Security BearerAuth
// @Produce json
// @Param id path string true "User ID"
// @Success 200 {object} GroupsDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /groups/user/{id} [get]
func (h *groupHandler) GetGroupByUserID(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id tidak valid"})
		return
	}
	if id != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
		return
	}
	groupsData, err := h.groupService.FindGroupByUserID(userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil group untuk user tersebut",
		})
		return
	}
	groupIDs := make([]uuid.UUID, 0, len(groupsData))
	for _, group := range groupsData {
		groupIDs = append(groupIDs, group.ID)
	}
	totalTransactions, err := h.groupService.CountGroupTransactions(groupIDs)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Gagal mengambil ringkasan grup",
		})
		return
	}
	groupsResponse := groups.FormatGroupResponses(groupsData)
	summary := groups.BuildGroupSummary(groupsData, totalTransactions)
	c.JSON(http.StatusOK, gin.H{
		"summary": summary,
		"data":    groupsResponse,
	})
}
