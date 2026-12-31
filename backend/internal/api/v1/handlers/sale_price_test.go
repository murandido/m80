package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/murandido/m-80-backend/internal/data"
	"github.com/murandido/m-80-backend/internal/sale"
	"gorm.io/gorm"
)

func decodeSale(t *testing.T, body []byte) saleSingleResponse {
	t.Helper()
	var resp saleSingleResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decoding the sale: %v (body: %s)", err, body)
	}
	return resp
}

// The amount to receive is typed as a total and kept as the difference from the computed
// price: the difference survives a later change to the rate, a discount works the same way,
// and typing the computed price back clears it.
func TestSaleAmountToReceiveIsKeptAsADifference(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client := seedClient(t, tx)
		target := seedClientSale(t, tx, client.ID, 110_000, time.Now())

		rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":130000}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		got := decodeSale(t, rec.Body.Bytes()).Data
		if got.AmountCents != 130_000 || got.PriceAdjustmentCents != 20_000 || got.ComputedAmountCents != 110_000 || got.BalanceCents != 130_000 {
			t.Errorf("sale = amount %d adjustment %d computed %d balance %d, want 130000/20000/110000/130000",
				got.AmountCents, got.PriceAdjustmentCents, got.ComputedAmountCents, got.BalanceCents)
		}

		// The rate moves: 1000 points at 1200,00 is 120000, and the +200 rides on top.
		if err := tx.Model(&data.Issuance{}).Where("id = ?", target.IssuanceID).
			Update("value_of_the_thousand", 120_000).Error; err != nil {
			t.Fatalf("changing the rate: %v", err)
		}
		amount, err := sale.AmountOf(tx, target.ID)
		if err != nil || amount.Cents != 140_000 {
			t.Errorf("amount after the rate changed = %d (%v), want 140000", amount.Cents, err)
		}

		// A discount, and then back to the computed price.
		got = decodeSale(t, callUpdateSale(t, tx, target.ID, `{"amount_cents":100000}`).Body.Bytes()).Data
		if got.AmountCents != 100_000 || got.PriceAdjustmentCents != -20_000 {
			t.Errorf("discounted sale = %d / %d, want 100000 / -20000", got.AmountCents, got.PriceAdjustmentCents)
		}
		got = decodeSale(t, callUpdateSale(t, tx, target.ID, `{"amount_cents":120000}`).Body.Bytes()).Data
		if got.PriceAdjustmentCents != 0 {
			t.Errorf("adjustment after typing the computed price = %d, want 0", got.PriceAdjustmentCents)
		}

		if rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":-1}`); rec.Code != http.StatusBadRequest {
			t.Errorf("negative amount: status %d, want 400", rec.Code)
		}
	})
}

// The client's lump sum covers the amount typed, not the computed one.
func TestClientPaymentCoversTheAdjustedAmount(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client := seedClient(t, tx)
		target := seedClientSale(t, tx, client.ID, 110_000, time.Now())
		if rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":130000}`); rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body: %s)", rec.Code, rec.Body.String())
		}

		if rec := callCreateClientPayment(t, tx, clientPaymentBody(client.ID, 130_000)); rec.Code != http.StatusCreated {
			t.Fatalf("client payment status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		if got := paidCentsOf(t, tx, target.ID); got != 130_000 {
			t.Errorf("paid = %d, want the adjusted 130000", got)
		}
		if credit := creditOf(t, tx, client.ID); credit != 0 {
			t.Errorf("credit = %d, want 0", credit)
		}
	})
}

// What went back to the client on a cancellation is what reached the sale less the fee, and
// it has to stay readable after the client's replay left only the fee on the sale: the
// lump sum was paid before the cancellation, so paid_cents falls to the fee and the rest is
// credit tied to no sale. received_cents keeps the figure from the moment of cancellation.
func TestCancelledSaleKeepsWhatItReceivedAfterTheCreditReplay(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client := seedClient(t, tx)
		target := seedClientSale(t, tx, client.ID, 110_000, time.Now())
		if rec := callCreateClientPayment(t, tx, clientPaymentBody(client.ID, 110_000)); rec.Code != http.StatusCreated {
			t.Fatalf("client payment status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		var issuance data.Issuance
		if err := tx.First(&issuance, "id = ?", target.IssuanceID).Error; err != nil {
			t.Fatalf("reading the issuance: %v", err)
		}
		if rec := callCancel(tx, issuance.ID, issuance.IssuerID, `{"refunded_points":1000,"cancellation_fee":30000}`); rec.Code != http.StatusOK {
			t.Fatalf("cancel status = %d (body: %s)", rec.Code, rec.Body.String())
		}

		// Any edit that returns the row will do; a note leaves the money alone.
		got := decodeSale(t, callUpdateSale(t, tx, target.ID, `{"note":"x"}`).Body.Bytes()).Data
		if got.PaidCents != 30_000 || creditOf(t, tx, client.ID) != 80_000 {
			t.Fatalf("paid %d credit %d, want 30000 / 80000: the lump sum should have left the sale", got.PaidCents, creditOf(t, tx, client.ID))
		}
		if got.ReceivedCents != 110_000 {
			t.Errorf("received = %d, want 110000", got.ReceivedCents)
		}

		// The figure is stored on the issuance, which is what survives the replay.
		var stored data.Issuance
		if err := tx.First(&stored, "id = ?", issuance.ID).Error; err != nil || stored.ReceivedAtCancellationCents == nil || *stored.ReceivedAtCancellationCents != 110_000 {
			t.Errorf("stored received at cancellation = %v (%v), want 110000", stored.ReceivedAtCancellationCents, err)
		}
	})
}

// Typing on a cancelled line sets what goes back to the client, and the fee kept is what the
// sale received beyond it. The client's credit follows: it is the lump sum less the fee.
func TestCancelledSaleAmountIsWhatGoesBackToTheClient(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		client := seedClient(t, tx)
		target := seedClientSale(t, tx, client.ID, 110_000, time.Now())
		if rec := callCreateClientPayment(t, tx, clientPaymentBody(client.ID, 110_000)); rec.Code != http.StatusCreated {
			t.Fatalf("client payment status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		var issuance data.Issuance
		if err := tx.First(&issuance, "id = ?", target.IssuanceID).Error; err != nil {
			t.Fatalf("reading the issuance: %v", err)
		}
		if rec := callCancel(tx, issuance.ID, issuance.IssuerID, `{"refunded_points":1000}`); rec.Code != http.StatusOK {
			t.Fatalf("cancel status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		if credit := creditOf(t, tx, client.ID); credit != 110_000 {
			t.Fatalf("credit with no fee = %d, want everything back (110000)", credit)
		}

		// Give back only 800: the sale keeps 300 as the fee.
		rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":80000}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		got := decodeSale(t, rec.Body.Bytes()).Data
		if got.CancellationFeeCents != 30_000 || got.ReceivedCents != 110_000 {
			t.Errorf("fee %d received %d, want 30000 / 110000", got.CancellationFeeCents, got.ReceivedCents)
		}
		if credit := creditOf(t, tx, client.ID); credit != 80_000 {
			t.Errorf("credit = %d, want 80000", credit)
		}

		// Giving back everything clears the fee; more than was received is refused.
		if rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":110000}`); rec.Code != http.StatusOK {
			t.Fatalf("full refund status = %d (body: %s)", rec.Code, rec.Body.String())
		}
		if credit := creditOf(t, tx, client.ID); credit != 110_000 {
			t.Errorf("credit after a full refund = %d, want 110000", credit)
		}
		if rec := callUpdateSale(t, tx, target.ID, `{"amount_cents":110001}`); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("refund above what was received: status %d, want 422", rec.Code)
		}
	})
}
