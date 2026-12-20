package handler

import (
	"bytes"
	"catatan-keuangan/modules/invitations"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubInvitationService struct {
	acceptErr  error
	declineErr error
	revokeErr  error
}

func (s *stubInvitationService) SendInvitationGroup(context.Context, uuid.UUID, invitations.InvitationRequest) (invitations.SendInvitationResult, error) {
	return invitations.SendInvitationResult{}, nil
}
func (s *stubInvitationService) AcceptInvitationGroup(uuid.UUID, invitations.AcceptInvitationRequest) (invitations.Invitation, error) {
	return invitations.Invitation{}, s.acceptErr
}
func (s *stubInvitationService) DeclineInvitationGroup(uuid.UUID, string) (invitations.Invitation, error) {
	return invitations.Invitation{}, s.declineErr
}
func (s *stubInvitationService) RevokeInvitation(uuid.UUID, uuid.UUID) error {
	return s.revokeErr
}
func (s *stubInvitationService) GetPendingForUser(uuid.UUID) ([]invitations.PendingInvitationResponse, error) {
	return nil, nil
}
func (s *stubInvitationService) GetPendingByGroup(uuid.UUID, uuid.UUID) ([]invitations.Invitation, error) {
	return nil, nil
}
func (s *stubInvitationService) PreviewByToken(uuid.UUID, string, *uuid.UUID) (invitations.InvitationPreviewResponse, error) {
	return invitations.InvitationPreviewResponse{}, nil
}

func TestInvitationRaceConflictsReturn409(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	invID := uuid.New()

	svc := &stubInvitationService{
		acceptErr:  invitations.ErrInvitationNotPendingOrExpired,
		declineErr: invitations.ErrInvitationNotPendingOrExpired,
		revokeErr:  invitations.ErrInvitationNotPending,
	}
	h := NewInvitationHandler(svc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.POST("/invitations/accept", h.AcceptInvitationGroupHandler)
	r.POST("/invitations/decline", h.DeclineInvitationGroupHandler)
	r.DELETE("/invitations/:id", h.RevokeInvitationHandler)

	reqAccept := httptest.NewRequest(http.MethodPost, "/invitations/accept", bytes.NewBufferString(`{"token":"abc"}`))
	reqAccept.Header.Set("Content-Type", "application/json")
	recAccept := httptest.NewRecorder()
	r.ServeHTTP(recAccept, reqAccept)
	if recAccept.Code != http.StatusConflict {
		t.Fatalf("expected 409 on accept race conflict, got %d", recAccept.Code)
	}

	reqDecline := httptest.NewRequest(http.MethodPost, "/invitations/decline", bytes.NewBufferString(`{"token":"abc"}`))
	reqDecline.Header.Set("Content-Type", "application/json")
	recDecline := httptest.NewRecorder()
	r.ServeHTTP(recDecline, reqDecline)
	if recDecline.Code != http.StatusConflict {
		t.Fatalf("expected 409 on decline race conflict, got %d", recDecline.Code)
	}

	reqRevoke := httptest.NewRequest(http.MethodDelete, "/invitations/"+invID.String(), nil)
	recRevoke := httptest.NewRecorder()
	r.ServeHTTP(recRevoke, reqRevoke)
	if recRevoke.Code != http.StatusConflict {
		t.Fatalf("expected 409 on revoke race conflict, got %d", recRevoke.Code)
	}
}
