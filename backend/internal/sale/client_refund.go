package sale

import (
	"errors"
	"time"

	"github.com/murandido/m-80-backend/internal/data"
	"gorm.io/gorm"
)

// ErrRefundExceedsCredit is a refund of more than the client has in credit: the money
// handed back has to come out of something.
var ErrRefundExceedsCredit = errors.New("refund exceeds the client's credit")

// ErrClientRefundNotFound is undoing a refund that does not exist or was already undone.
var ErrClientRefundNotFound = errors.New("client refund not found")

// ErrCreditBelowRefunds is a change that would leave the client's credit negative because
// refunds were already taken out of it: undoing the payment that funded them, for example.
// The refund has to be undone first.
var ErrCreditBelowRefunds = errors.New("credit would fall below what was already refunded")

// RefundClientCredit records money handed back to a client and takes it off their credit.
// The credit is read under the client lock, so two refunds at once cannot both spend it.
// No replay runs: the refund only takes what no sale was using, so one would change nothing.
// Every later replay holds the money back (see withholdRefunds).
// saleID names the cancelled line it came from, when there is one.
func RefundClientCredit(tx *gorm.DB, clientID string, saleID *string, cents int, paidOn time.Time, note *string, actorID string) (data.ClientRefund, int, error) {
	if err := lockClient(tx, clientID); err != nil {
		return data.ClientRefund{}, 0, err
	}
	credit, err := CreditOf(tx, clientID)
	if err != nil {
		return data.ClientRefund{}, 0, err
	}
	if cents > credit {
		return data.ClientRefund{}, 0, ErrRefundExceedsCredit
	}

	refund := data.ClientRefund{
		ClientID:    clientID,
		SaleID:      saleID,
		AmountCents: cents,
		PaidOn:      paidOn,
		Note:        note,
		CreatedByID: actorID,
	}
	if err := tx.Create(&refund).Error; err != nil {
		return data.ClientRefund{}, 0, err
	}
	return refund, credit - cents, nil
}

// UndoClientRefund takes a refund back: the row stays, marked undone, and the money is the
// client's again, so the replay runs and it covers their open sales before becoming credit.
// It returns the sales whose lines changed.
func UndoClientRefund(tx *gorm.DB, refundID, actorID string) (saleIDs []string, credit int, err error) {
	var refund data.ClientRefund
	err = tx.First(&refund, "id = ? AND deleted_at IS NULL", refundID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, 0, ErrClientRefundNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if err := lockClient(tx, refund.ClientID); err != nil {
		return nil, 0, err
	}
	// Under the lock, so two operators undoing the same refund cannot both succeed.
	res := tx.Model(&data.ClientRefund{}).
		Where("id = ? AND deleted_at IS NULL", refundID).
		Updates(map[string]any{"deleted_at": time.Now(), "deleted_by_id": actorID})
	if res.Error != nil {
		return nil, 0, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, 0, ErrClientRefundNotFound
	}
	if saleIDs, err = RebalanceClient(tx, refund.ClientID); err != nil {
		return nil, 0, err
	}
	credit, err = CreditOf(tx, refund.ClientID)
	return saleIDs, credit, err
}
