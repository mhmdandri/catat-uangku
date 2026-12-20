package handler

import (
	"catatan-keuangan/modules/notifications"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type stubNotificationService struct {
	listResult   notifications.PaginatedNotificationsResult
	unreadCount  int64
	readItem     notifications.NotificationResponse
	readErr      error
	markAllCount int64
	deleteErr    error
	lastUnread   bool
	lastPage     int
	lastLimit    int
}

func (s *stubNotificationService) List(_ uuid.UUID, unreadOnly bool, page, limit int) (notifications.PaginatedNotificationsResult, error) {
	s.lastUnread = unreadOnly
	s.lastPage = page
	s.lastLimit = limit
	return s.listResult, nil
}
func (s *stubNotificationService) GetUnreadCount(_ uuid.UUID) (int64, error) { return s.unreadCount, nil }
func (s *stubNotificationService) MarkAsRead(_, _ uuid.UUID) (notifications.NotificationResponse, error) {
	return s.readItem, s.readErr
}
func (s *stubNotificationService) MarkAllAsRead(_ uuid.UUID) (int64, error) { return s.markAllCount, nil }
func (s *stubNotificationService) Delete(_, _ uuid.UUID) error              { return s.deleteErr }
func (s *stubNotificationService) LookupGroupName(_ uuid.UUID) string       { return "" }
func (s *stubNotificationService) LookupUserName(_ uuid.UUID) string        { return "" }
func (s *stubNotificationService) LookupActiveGroupMemberIDs(_ uuid.UUID) []uuid.UUID {
	return nil
}
func (s *stubNotificationService) NotifyGroupInvitation(_, _, _ uuid.UUID, _, _, _, _, _ string, _ time.Time) {
}
func (s *stubNotificationService) SyncPendingInvitationNotifications(_ uuid.UUID, _ string) {}
func (s *stubNotificationService) NotifyInvitationAccepted(_, _, _, _ uuid.UUID, _ string)  {}
func (s *stubNotificationService) NotifyInvitationDeclined(_, _, _, _ uuid.UUID)            {}
func (s *stubNotificationService) NotifyGroupTransactionCreated(_, _, _ uuid.UUID, _, _ string, _ float64, _ string) {
}
func (s *stubNotificationService) NotifyGroupTransferCreated(_ notifications.GroupTransferNotifyParams) {
}
func (s *stubNotificationService) NotifyGroupTransactionUpdated(_ notifications.GroupTransactionUpdatedParams) {
}
func (s *stubNotificationService) NotifyGroupTransactionDeleted(_, _, _ uuid.UUID, _, _ string, _ float64, _ string) {
}
func (s *stubNotificationService) NotifyGroupMemberRemoved(_, _, _ uuid.UUID, _ string) {}
func (s *stubNotificationService) NotifyGroupDeleted(_, _ uuid.UUID, _ string, _ []uuid.UUID) {
}

func setupNotificationRouter(svc notifications.Service, userID uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	h := NewNotificationHandler(svc)
	r.GET("/api/v1/notifications", h.GetNotificationsHandler)
	r.GET("/api/v1/notifications/unread-count", h.GetUnreadCountHandler)
	r.PUT("/api/v1/notifications/read-all", h.MarkAllAsReadHandler)
	r.PUT("/api/v1/notifications/:id/read", h.MarkAsReadHandler)
	r.DELETE("/api/v1/notifications/:id", h.DeleteNotificationHandler)
	return r
}

func TestNotificationHandlers(t *testing.T) {
	userID := uuid.New()
	notifID := uuid.New()
	stub := &stubNotificationService{
		unreadCount: 4,
		listResult: notifications.PaginatedNotificationsResult{
			Data:        []notifications.NotificationResponse{{ID: notifID, Title: "Tes", IsRead: false}},
			UnreadCount: 4,
			Pagination:  notifications.NotificationPagination{Page: 2, Limit: 8, TotalItems: 10, TotalPages: 2},
		},
		readItem:     notifications.NotificationResponse{ID: notifID, Title: "Tes", IsRead: true},
		markAllCount: 4,
	}

	router := setupNotificationRouter(stub, userID)

	// 1. GET list
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications?page=2&limit=8&unread_only=true", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !stub.lastUnread || stub.lastPage != 2 || stub.lastLimit != 8 {
		t.Fatalf("query params not forwarded: unread=%v page=%d limit=%d", stub.lastUnread, stub.lastPage, stub.lastLimit)
	}

	// 2. GET unread-count
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/notifications/unread-count", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var countBody map[string]int64
	_ = json.Unmarshal(w.Body.Bytes(), &countBody)
	if countBody["unread_count"] != 4 {
		t.Fatalf("expected unread_count 4, got %v", countBody)
	}

	// 3. PUT mark-as-read with invalid UUID -> 400
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/notifications/not-a-uuid/read", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}

	// 4. PUT mark-as-read not found -> 404
	stub.readErr = notifications.ErrNotificationNotFound
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/notifications/"+notifID.String()+"/read", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}

	// 5. PUT read-all -> 200
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/v1/notifications/read-all", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// 6. DELETE not found -> 404, then success -> 200
	stub.deleteErr = notifications.ErrNotificationNotFound
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/notifications/"+notifID.String(), nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
	stub.deleteErr = nil
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/notifications/"+notifID.String(), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}
