package handler

import (
	"catatan-keuangan/modules/common"
	"catatan-keuangan/modules/invitations"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type invitationHandler struct {
	invitationService invitations.Service
}

func NewInvitationHandler(invitationService invitations.Service) *invitationHandler {
	return &invitationHandler{invitationService}
}

// SendInvitationGroupHandler godoc
// @Summary Kirim undangan group
// @Tags Invitations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body invitations.InvitationRequest true "Data undangan"
// @Success 201 {object} InvitationDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /invitations [post]
func (h *invitationHandler) SendInvitationGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var invitationRequest invitations.InvitationRequest
	if err := c.ShouldBindJSON(&invitationRequest); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Data undangan tidak valid",
		})
		return
	}
	result, err := h.invitationService.SendInvitationGroup(c.Request.Context(), userID, invitationRequest)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "hanya owner atau admin yang dapat mengundang anggota"})
			return
		}
		if errors.Is(err, invitations.ErrDuplicatePendingInvitation) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"data":       result.Invitation,
		"email_sent": result.EmailSent,
	})
}

// AcceptInvitationGroupHandler godoc
// @Summary Terima undangan group
// @Tags Invitations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body invitations.AcceptInvitationRequest true "Data penerimaan undangan"
// @Success 200 {object} InvitationDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /invitations/accept [post]
func (h *invitationHandler) AcceptInvitationGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var tokenRequest invitations.AcceptInvitationRequest
	if err := c.ShouldBindJSON(&tokenRequest); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Token undangan wajib diisi",
		})
		return
	}
	acceptedInvitation, err := h.invitationService.AcceptInvitationGroup(userID, tokenRequest)
	if err != nil {
		writeInvitationActionError(c, err, "undangan bukan untuk akun email Anda")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": acceptedInvitation,
	})
}

// DeclineInvitationGroupHandler godoc
// @Summary Tolak undangan group
// @Tags Invitations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body invitations.DeclineInvitationRequest true "Token undangan"
// @Success 200 {object} InvitationDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /invitations/decline [post]
func (h *invitationHandler) DeclineInvitationGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var req invitations.DeclineInvitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Token undangan wajib diisi"})
		return
	}
	declined, err := h.invitationService.DeclineInvitationGroup(userID, req.Token)
	if err != nil {
		writeInvitationActionError(c, err, "undangan bukan untuk akun email Anda")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": declined})
}

// RevokeInvitationHandler godoc
// @Summary Batalkan undangan group
// @Tags Invitations
// @Security BearerAuth
// @Produce json
// @Param id path string true "Invitation ID"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Router /invitations/{id} [delete]
func (h *invitationHandler) RevokeInvitationHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id undangan tidak valid"})
		return
	}
	if err := h.invitationService.RevokeInvitation(userID, id); err != nil {
		writeInvitationActionError(c, err, "akses tidak diizinkan")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Undangan berhasil dibatalkan"})
}

func writeInvitationActionError(c *gin.Context, err error, forbiddenMsg string) {
	if errors.Is(err, common.ErrForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"error": forbiddenMsg})
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "undangan tidak ditemukan"})
		return
	}
	if errors.Is(err, invitations.ErrInvitationNotPendingOrExpired) ||
		errors.Is(err, invitations.ErrInvitationNotPending) ||
		errors.Is(err, invitations.ErrAlreadyGroupMember) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
}

// GetPendingInvitationsForUserHandler godoc
// @Summary Daftar undangan group masuk untuk user saat ini
// @Tags Invitations
// @Security BearerAuth
// @Produce json
// @Success 200 {object} PendingInvitationsDataResponse
// @Failure 400 {object} ErrorResponse
// @Router /invitations/pending [get]
func (h *invitationHandler) GetPendingInvitationsForUserHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	list, err := h.invitationService.GetPendingForUser(userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

// GetPendingInvitationsByGroupHandler godoc
// @Summary Daftar undangan tertunda untuk sebuah group
// @Tags Invitations
// @Security BearerAuth
// @Produce json
// @Param id path string true "Group ID"
// @Success 200 {object} GroupInvitationsDataResponse
// @Failure 400 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Router /invitations/group/{id} [get]
func (h *invitationHandler) GetPendingInvitationsByGroupHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	groupID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
		return
	}
	list, err := h.invitationService.GetPendingByGroup(userID, groupID)
	if err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func (h *invitationHandler) PreviewInvitationHandler(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	token := c.Query("token")
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Token undangan wajib diisi"})
		return
	}
	var expectedGroupID *uuid.UUID
	if rawGroupID := c.Query("group_id"); rawGroupID != "" {
		parsed, err := uuid.Parse(rawGroupID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "group_id tidak valid"})
			return
		}
		expectedGroupID = &parsed
	}
	preview, err := h.invitationService.PreviewByToken(userID, token, expectedGroupID)
	if err != nil {
		writeInvitationActionError(c, err, "undangan ini ditujukan untuk akun email lain")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": preview})
}
