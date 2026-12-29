package data

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ClientRefund is money the agency handed back to a client out of their credit. It is not a
// sale payment and writes no line on any sale: CreditOf subtracts it, and the client replay
// holds it back so the money that left cannot cover another ticket. Only
// internal/sale/client_refund.go writes these. SaleID, when set, names the cancelled line the money came from and is purely
// informational.
//
// Soft-deleted by hand, like ClientPayment, because the history lists undone rows too.
type ClientRefund struct {
	ID          string     `gorm:"primaryKey;type:uuid" json:"id"`
	ClientID    string     `gorm:"column:client_id;type:uuid;not null" json:"client_id"`
	SaleID      *string    `gorm:"column:sale_id;type:uuid" json:"sale_id"`
	AmountCents int        `gorm:"column:amount_cents;not null" json:"amount_cents"`
	PaidOn      time.Time  `gorm:"column:paid_on;type:date;not null" json:"paid_on"`
	Note        *string    `gorm:"column:note;type:text" json:"note"`
	CreatedByID string     `gorm:"column:created_by_id;type:uuid;not null" json:"created_by_id"`
	CreatedBy   *User      `gorm:"foreignKey:CreatedByID;references:ID" json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	DeletedAt   *time.Time `gorm:"column:deleted_at" json:"deleted_at"`
	DeletedByID *string    `gorm:"column:deleted_by_id;type:uuid" json:"deleted_by_id"`
	DeletedBy   *User      `gorm:"foreignKey:DeletedByID;references:ID" json:"deleted_by,omitempty"`
}

func (cr *ClientRefund) BeforeCreate(tx *gorm.DB) error {
	if cr.ID == "" {
		cr.ID = uuid.New().String()
	}
	return nil
}
