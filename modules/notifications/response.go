package notifications

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

type NotificationResponse struct {
	ID          uuid.UUID   `json:"id"`
	Type        string      `json:"type"`
	Title       string      `json:"title"`
	Message     string      `json:"message"`
	GroupID     *uuid.UUID  `json:"group_id,omitempty"`
	ActorUserID *uuid.UUID  `json:"actor_user_id,omitempty"`
	EntityType  *string     `json:"entity_type,omitempty"`
	EntityID    *uuid.UUID  `json:"entity_id,omitempty"`
	Metadata    MetadataMap `json:"metadata"`
	IsRead      bool        `json:"is_read"`
	ReadAt      *time.Time  `json:"read_at"`
	CreatedAt   time.Time   `json:"created_at"`
}

type NotificationPagination struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalItems int64 `json:"total_items"`
	TotalPages int   `json:"total_pages"`
}

type PaginatedNotificationsResult struct {
	Data        []NotificationResponse `json:"data"`
	UnreadCount int64                  `json:"unread_count"`
	Pagination  NotificationPagination `json:"pagination"`
}

func FormatNotificationResponse(n Notification, metadata MetadataMap) NotificationResponse {
	meta := metadata
	if meta == nil {
		meta = n.Metadata.Clone()
	}
	return NotificationResponse{
		ID:          n.ID,
		Type:        n.Type,
		Title:       n.Title,
		Message:     n.Message,
		GroupID:     n.GroupID,
		ActorUserID: n.ActorUserID,
		EntityType:  n.EntityType,
		EntityID:    n.EntityID,
		Metadata:    meta,
		IsRead:      n.ReadAt != nil,
		ReadAt:      n.ReadAt,
		CreatedAt:   n.CreatedAt,
	}
}

func FormatAmount(amount float64, currency string) string {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "IDR"
	}

	absVal := math.Abs(amount)
	intPart := int64(math.Floor(absVal))
	frac := math.Round((absVal - float64(intPart)) * 100)
	if frac >= 100 {
		intPart++
		frac = 0
	}

	intStr := formatThousands(intPart, '.')
	sign := ""
	if amount < 0 {
		sign = "-"
	}

	if cur == "IDR" {
		if frac > 0 {
			return fmt.Sprintf("%sRp%s,%02d", sign, intStr, int(frac))
		}
		return fmt.Sprintf("%sRp%s", sign, intStr)
	}

	if frac > 0 {
		return fmt.Sprintf("%s%s %s,%02d", sign, cur, intStr, int(frac))
	}
	return fmt.Sprintf("%s%s %s", sign, cur, intStr)
}

func formatThousands(n int64, sep byte) string {
	raw := fmt.Sprintf("%d", n)
	length := len(raw)
	if length <= 3 {
		return raw
	}
	var b strings.Builder
	first := length % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(raw[:first])
	for i := first; i < length; i += 3 {
		b.WriteByte(sep)
		b.WriteString(raw[i : i+3])
	}
	return b.String()
}
