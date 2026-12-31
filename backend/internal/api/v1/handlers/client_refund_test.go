package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/murandido/m-80-backend/internal/access"
	"github.com/murandido/m-80-backend/internal/api/v1/schemas"
	"github.com/murandido/m-80-backend/internal/data"
	"github.com/murandido/m-80-backend/internal/events"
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
	if rec := callCancel(tx, issuance.ID, issuance.IssuerID, `{"refunded_points":1000}`); rec.Code != 200 {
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

// Money handed back is gone: a ticket linked to the client afterwards is owed in full, and
// undoing the refund makes the money cover it.
func TestRefundClientCredit_DoesNotPayTheNextSale(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, cancelled := seedClientWithCancelledCredit(t, tx, 121_234)
		refund := refundOf(t, tx, client, &cancelled.ID, 121_234)

		next := seedClientSale(t, tx, client.ID, 129_699, time.Now())
		if _, err := rebalanceClient(tx, client.ID); err != nil {
			t.Fatalf("rebalancing: %v", err)
		}
		if got := paidCentsOf(t, tx, next.ID); got != 0 {
			t.Errorf("paid on the new sale = %d, want 0: the credit was handed back", got)
		}
		if credit := creditOf(t, tx, client.ID); credit != 0 {
			t.Errorf("credit = %d, want 0", credit)
		}

		actor := createUser(t, tx, "Desfaz "+uuid.New().String()[:8])
		saleIDs, credit, err := sale.UndoClientRefund(tx, refund.ID, actor.ID)
		if err != nil || credit != 0 {
			t.Fatalf("undo: credit %d err %v, want 0", credit, err)
		}
		if len(saleIDs) != 1 || saleIDs[0] != next.ID {
			t.Errorf("sales changed by the undo = %v, want only %s", saleIDs, next.ID)
		}
		if got := paidCentsOf(t, tx, next.ID); got != 121_234 {
			t.Errorf("paid on the new sale after the undo = %d, want 121234", got)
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

func callClientRefund(t *testing.T, tx *gorm.DB, body string) *httptest.ResponseRecorder {
	t.Helper()
	handler := NewSaleHandler(tx, events.NewBroker())
	actor := createUser(t, tx, "Operador "+uuid.New().String()[:8])
	req := httptest.NewRequest(http.MethodPost, "/sales/client-refunds", strings.NewReader(body))
	req = req.WithContext(asUser(req.Context(), actor))
	rec := httptest.NewRecorder()
	handler.CreateClientRefund(rec, req)
	return rec
}

// The refund through the API: it shows on the cancelled line it came from, in the history
// beside the payments, and a refund above the credit answers 422.
func TestClientRefundAPI_LineHistoryAndLimit(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client, cancelled := seedClientWithCancelledCredit(t, tx, 110_000)

		body := `{"client_id":"` + client.ID + `","sale_id":"` + cancelled.ID + `","amount_cents":80000,"paid_on":"2026-12-01"}`
		rec := callClientRefund(t, tx, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		if credit := creditOf(t, tx, client.ID); credit != 30_000 {
			t.Errorf("credit = %d, want 30000", credit)
		}

		// The line carries what went back.
		listed := findSale(callGetSales(t, tx, "date_from="+spDay(t, 0)+"&date_to="+spDay(t, 0)), cancelled.ID)
		if listed == nil || listed.RefundedCents != 80_000 {
			t.Errorf("refunded on the line = %v, want 80000", listed)
		}

		// The history lists it beside the payments.
		handler := NewSaleHandler(tx, events.NewBroker())
		req := httptest.NewRequest(http.MethodGet, "/sales/client-payments?client_id="+client.ID, nil)
		req = withScope(req, access.FullScope())
		hist := httptest.NewRecorder()
		handler.GetClientPayments(hist, req)
		var resp struct {
			Data schemas.ClientPaymentHistoryResponse `json:"data"`
		}
		if err := json.Unmarshal(hist.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding the history: %v (body: %s)", err, hist.Body.String())
		}
		if len(resp.Data.Refunds) != 1 || resp.Data.Refunds[0].AmountCents != 80_000 || resp.Data.CreditCents != 30_000 {
			t.Errorf("history = %+v, want one refund of 80000 and credit 30000", resp.Data)
		}

		// More than the credit left is refused, and another client's line cannot be linked.
		over := `{"client_id":"` + client.ID + `","amount_cents":30001,"paid_on":"2026-12-01"}`
		if rec := callClientRefund(t, tx, over); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("refund above the credit: status %d, want 422", rec.Code)
		}
		other := seedClient(t, tx)
		foreign := `{"client_id":"` + other.ID + `","sale_id":"` + cancelled.ID + `","amount_cents":100,"paid_on":"2026-12-01"}`
		if rec := callClientRefund(t, tx, foreign); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("link to another client's sale: status %d, want 422", rec.Code)
		}
	})
}
