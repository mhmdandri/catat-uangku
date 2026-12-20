package notifications

import (
	"time"

	"github.com/google/uuid"
)

type Notification struct {
	ID          uuid.UUID   `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	UserID      uuid.UUID   `gorm:"type:uuid;not null;index" json:"user_id"`
	ActorUserID *uuid.UUID  `gorm:"type:uuid;index" json:"actor_user_id,omitempty"`
	Type        string      `gorm:"type:varchar(64);not null;index" json:"type"`
	Title       string      `gorm:"type:varchar(200);not null" json:"title"`
	Message     string      `gorm:"type:text;not null" json:"message"`
	GroupID     *uuid.UUID  `gorm:"type:uuid;index" json:"group_id,omitempty"`
	EntityType  *string     `gorm:"type:varchar(50)" json:"entity_type,omitempty"`
	EntityID    *uuid.UUID  `gorm:"type:uuid;index" json:"entity_id,omitempty"`
	Metadata    MetadataMap `gorm:"type:jsonb;not null;default:'{}'" json:"metadata"`
	ReadAt      *time.Time  `gorm:"index" json:"read_at"`
	CreatedAt   time.Time   `gorm:"not null" json:"created_at"`
}
