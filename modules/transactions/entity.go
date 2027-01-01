package transactions

import (
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/categories"
	transactionlines "catatan-keuangan/modules/transaction_lines"
	"time"

	"github.com/google/uuid"
)

type Transactions struct {
	ID              uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	GroupID         *uuid.UUID `gorm:"type:uuid;index" json:"group_id"`
	CategoryID      uuid.UUID  `gorm:"type:uuid;not null;index" json:"category_id"`
	CreatedByUserID uuid.UUID  `gorm:"type:uuid;not null;index" json:"created_by_user_id"`
	Title           string     `gorm:"type:varchar(255);not null" json:"title"`
	Date            time.Time  `gorm:"not null" json:"date"`
	Type            string     `gorm:"type:varchar(50);not null" json:"type"`
	TotalAmount     float64    `gorm:"not null" json:"total_amount"`
	Scope           string     `gorm:"type:varchar(50);not null" json:"scope"`
	IsTransfer      bool       `gorm:"not null;default:false" json:"is_transfer"`
	TransferID      *uuid.UUID `gorm:"type:uuid;index" json:"transfer_id,omitempty"`
	PrivateToUserID *uuid.UUID `gorm:"type:uuid;index" json:"private_to_user_id,omitempty"`
	Description     *string    `gorm:"type:text" json:"description,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	Category         categories.Category                `gorm:"foreignKey:CategoryID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"category,omitempty"`
	TransactionLines []transactionlines.TransactionLine `gorm:"foreignKey:TransactionID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"transaction_lines,omitempty"`
	Attachments      []attachments.Attachment           `gorm:"foreignKey:TransactionID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"attachments,omitempty"`
}
