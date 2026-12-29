package splitbills

import (
	"time"

	"github.com/google/uuid"
)

type SplitBill struct {
	ID                   uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	CreatedByUserID      uuid.UUID  `gorm:"type:uuid;not null;index" json:"created_by_user_id"`
	PaidByUserID         uuid.UUID  `gorm:"type:uuid;not null;index" json:"paid_by_user_id"`
	Title                string     `gorm:"type:varchar(150);not null" json:"title"`
	Description          string     `gorm:"type:text" json:"description"`
	TotalAmount          float64    `gorm:"type:numeric(15,2);not null" json:"total_amount"`
	TaxAmount            float64    `gorm:"type:numeric(15,2);not null;default:0" json:"tax_amount"`
	ServiceAmount        float64    `gorm:"type:numeric(15,2);not null;default:0" json:"service_amount"`
	DiscountAmount       float64    `gorm:"type:numeric(15,2);not null;default:0" json:"discount_amount"`
	Currency             string     `gorm:"type:varchar(10);not null;default:'IDR'" json:"currency"`
	SplitType            string     `gorm:"type:varchar(20);not null" json:"split_type"` // "equal" | "itemized"
	Date                 time.Time  `gorm:"not null" json:"date"`
	Status               string     `gorm:"type:varchar(20);not null;default:'open';index" json:"status"` // "open" | "settled"
	ExpenseTransactionID *uuid.UUID `gorm:"type:uuid" json:"expense_transaction_id,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`

	Shares []SplitBillShare `gorm:"foreignKey:SplitBillID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"shares,omitempty"`
	Items  []SplitBillItem  `gorm:"foreignKey:SplitBillID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"items,omitempty"`
}

type SplitBillShare struct {
	ID                    uuid.UUID  `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	SplitBillID           uuid.UUID  `gorm:"type:uuid;not null;index" json:"split_bill_id"`
	UserID                *uuid.UUID `gorm:"type:uuid;index" json:"user_id,omitempty"`
	GuestName             string     `gorm:"type:varchar(100)" json:"guest_name,omitempty"`
	IsPayer               bool       `gorm:"not null;default:false" json:"is_payer"`
	AmountOwed            float64    `gorm:"type:numeric(15,2);not null" json:"amount_owed"`
	IsPaid                bool       `gorm:"not null;default:false" json:"is_paid"`
	PaidAt                *time.Time `json:"paid_at,omitempty"`
	ReceiverTransactionID *uuid.UUID `gorm:"type:uuid" json:"receiver_transaction_id,omitempty"`

	// Self-service payment confirmation link (one-time, expires after 7 days or when used)
	PaymentToken          *string    `gorm:"type:varchar(64);uniqueIndex" json:"payment_token,omitempty"`
	PaymentTokenExpiresAt *time.Time `json:"payment_token_expires_at,omitempty"`
	PaymentTokenUsedAt    *time.Time `json:"payment_token_used_at,omitempty"`
	PaymentMethod         string     `gorm:"type:varchar(20);default:''" json:"payment_method,omitempty"`        // "transfer" | "cash"
	VerificationStatus    string     `gorm:"type:varchar(30);default:'none'" json:"verification_status,omitempty"` // "none" | "pending_review" | "ocr_matched" | "ocr_mismatch" | "verified"
	VerificationNote      string     `gorm:"type:text" json:"verification_note,omitempty"`

	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

type SplitBillItem struct {
	ID              uuid.UUID `gorm:"type:uuid;default:uuid_generate_v4();primaryKey" json:"id"`
	SplitBillID     uuid.UUID `gorm:"type:uuid;not null;index" json:"split_bill_id"`
	Name            string    `gorm:"type:varchar(150);not null" json:"name"`
	UnitPrice       float64   `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	Quantity        int       `gorm:"not null;default:1" json:"quantity"`
	AssignedIndices string    `gorm:"type:text;not null" json:"assigned_indices"` // JSON array of participant display names/keys
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
