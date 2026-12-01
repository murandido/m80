package handlers

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/murandido/m-80-backend/internal/data"
	"github.com/murandido/m-80-backend/internal/sale"
	"gorm.io/gorm"
)

// A client with a cancelled, fully paid ticket: the price sits in their credit.
func seedClientWithCancelledCredit(t *testing.T, tx *gorm.DB, price int) (data.Client, data.Sale) {
	t.Helper()
	client := seedClient(t, tx)
	target := seedClientSale(t, tx, client.ID, price, time.Now())
	if rec := callCreateClientPayment(t, tx, clientPaymentBody(client.ID, price)); rec.Code != 201 {
		t.Fatalf("client payment status = %d (body: %s)", rec.Code, rec.Body.String())
	}
	var issuance data.Issuance
	if err := tx.First(&issuance, "id = ?", target.IssuanceID).Error; err != nil {
		t.Fatalf("reading the issuance: %v", err)
	}
	if rec := callCancel(tx, issuance.ID, issuance.IssuerID, `{}`); rec.Code != 200 {
		t.Fatalf("cancel status = %d (body: %s)", rec.Code, rec.Body.String())
	}
	if credit := creditOf(t, tx, client.ID); credit != price {
		t.Fatalf("credit after the cancellation = %d, want %d", credit, price)
	}
	return client, target
}

func refundOf(t *testing.T, tx *gorm.DB, client data.Client, saleID *string, cents int) data.ClientRefund {
	t.Helper()
	actor := createUser(t, tx, "Operador "+uuid.New().String()[:8])
	refund, _, err := sale.RefundClientCredit(tx, client.ID, saleID, cents, time.Now(), nil, actor.ID)
	if err != nil {
		t.Fatalf("refunding: %v", err)
	}
	return refund
}

// Handing money back takes it off the credit, never reopens a sale, and leaves no line in
// the sale's statement: the client replay has nothing to rebuild.
func TestRefundClientCredit_TakesItOffTheCreditOnly(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, cancelled := seedClientWithCancelledCredit(t, tx, 110_000)
		linesBefore := paidCentsOf(t, tx, cancelled.ID)

		refund := refundOf(t, tx, client, &cancelled.ID, 80_000)
		if credit := creditOf(t, tx, client.ID); credit != 30_000 {
			t.Errorf("credit after refunding 80000 = %d, want 30000", credit)
		}
		if got := paidCentsOf(t, tx, cancelled.ID); got != linesBefore {
			t.Errorf("paid on the cancelled sale moved from %d to %d", linesBefore, got)
		}

		// A replay must not touch the refund or give the credit back.
		if _, err := rebalanceClient(tx, client.ID); err != nil {
			t.Fatalf("rebalancing: %v", err)
		}
		if credit := creditOf(t, tx, client.ID); credit != 30_000 {
			t.Errorf("credit after a replay = %d, want 30000", credit)
		}

		// Undoing returns the credit by itself.
		actor := createUser(t, tx, "Desfaz "+uuid.New().String()[:8])
		if _, credit, err := sale.UndoClientRefund(tx, refund.ID, actor.ID); err != nil || credit != 110_000 {
			t.Errorf("undo: credit %d err %v, want 110000", credit, err)
		}
		if _, _, err := sale.UndoClientRefund(tx, refund.ID, actor.ID); !errors.Is(err, sale.ErrClientRefundNotFound) {
			t.Errorf("a second undo: %v, want ErrClientRefundNotFound", err)
		}
	})
}

// The money handed back has to come out of the credit the client has.
func TestRefundClientCredit_RefusesMoreThanTheCredit(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, _ := seedClientWithCancelledCredit(t, tx, 110_000)
		actor := createUser(t, tx, "Operador "+uuid.New().String()[:8])

		refundOf(t, tx, client, nil, 100_000)
		_, _, err := sale.RefundClientCredit(tx, client.ID, nil, 10_001, time.Now(), nil, actor.ID)
		if !errors.Is(err, sale.ErrRefundExceedsCredit) {
			t.Errorf("refunding above the credit: %v, want ErrRefundExceedsCredit", err)
		}
		if credit := creditOf(t, tx, client.ID); credit != 10_000 {
			t.Errorf("credit = %d, want 10000", credit)
		}
	})
}

// A payment that funded money already handed back cannot be undone until the refund is.
func TestUndoClientPayment_RefusedWhileItsMoneyWasRefunded(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, _ := seedClientWithCancelledCredit(t, tx, 110_000)
		refund := refundOf(t, tx, client, nil, 110_000)

		var payment data.ClientPayment
		if err := tx.First(&payment, "client_id = ?", client.ID).Error; err != nil {
			t.Fatalf("reading the payment: %v", err)
		}
		actor := createUser(t, tx, "Desfaz "+uuid.New().String()[:8])
		err := tx.Transaction(func(inner *gorm.DB) error {
			_, undoErr := sale.UndoClientPayment(inner, payment.ID, actor.ID)
			return undoErr
		})
		if !errors.Is(err, sale.ErrCreditBelowRefunds) {
			t.Fatalf("undoing the funded payment: %v, want ErrCreditBelowRefunds", err)
		}
		var still data.ClientPayment
		if err := tx.First(&still, "id = ? AND deleted_at IS NULL", payment.ID).Error; err != nil {
			t.Errorf("the payment was undone despite the refusal: %v", err)
		}

		if _, _, err := sale.UndoClientRefund(tx, refund.ID, actor.ID); err != nil {
			t.Fatalf("undoing the refund: %v", err)
		}
		if err := tx.Transaction(func(inner *gorm.DB) error {
			_, undoErr := sale.UndoClientPayment(inner, payment.ID, actor.ID)
			return undoErr
		}); err != nil {
			t.Errorf("undoing the payment after the refund: %v", err)
		}
	})
}

// Deleting a client must not erase the record of money that left.
func TestClientRefund_ClientWithRefundsCannotBeDeleted(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, _ := seedClientWithCancelledCredit(t, tx, 50_000)
		refundOf(t, tx, client, nil, 10_000)
		err := tx.Transaction(func(inner *gorm.DB) error {
			return inner.Delete(&data.Client{}, "id = ?", client.ID).Error
		})
		if err == nil {
			t.Error("deleting a client with refunds succeeded, want a foreign key refusal")
		}
	})
}
