package handlers

import (
	"net/http"
	"testing"
	"time"

	"github.com/murandido/m-80-backend/internal/data"
	"gorm.io/gorm"
)

// A ticket worth 1000,00: 1000 points at 500,00 per thousand plus 500,00 of taxes.
func seedTaxedClientSale(t *testing.T, tx *gorm.DB, clientID string) (data.Sale, data.Issuance) {
	t.Helper()
	target := seedClientSale(t, tx, clientID, 50_000, time.Now().AddDate(0, 0, -10))
	if err := tx.Model(&data.Issuance{}).Where("id = ?", target.IssuanceID).UpdateColumn("taxes", 50_000).Error; err != nil {
		t.Fatalf("setting the taxes: %v", err)
	}
	var issuance data.Issuance
	if err := tx.First(&issuance, "id = ?", target.IssuanceID).Error; err != nil {
		t.Fatalf("reading the issuance: %v", err)
	}
	return target, issuance
}

// What the airline did not give back stays with the client's account: only the refund, less
// the fee, becomes credit. A no-show that returned part of the taxes used to credit the
// whole ticket.
func TestCancelIssuance_OnlyWhatCameBackBecomesCredit(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		paid       int
		wantCredit int
		wantOwed   int
		wantFee    int
	}{
		{"no-show returning part of the taxes", `{"refunded_points":0,"refunded_taxes":22000}`, 100_000, 22_000, 0, 78_000},
		{"half the points", `{"refunded_points":500}`, 100_000, 25_000, 0, 75_000},
		{"the fee comes on top", `{"refunded_taxes":22000,"cancellation_fee":2000}`, 100_000, 20_000, 0, 80_000},
		{"everything back", `{"refunded_points":1000,"refunded_taxes":50000}`, 100_000, 100_000, 0, 0},
		{"everything back, less a fee", `{"refunded_points":1000,"refunded_taxes":50000,"cancellation_fee":15000}`, 100_000, 85_000, 0, 15_000},
		{"nothing back", `{}`, 100_000, 0, 0, 100_000},
		{"unpaid no-show still owes the rest", `{"refunded_taxes":22000}`, 0, 0, 78_000, 78_000},
		{"unpaid, everything back", `{"refunded_points":1000,"refunded_taxes":50000}`, 0, 0, 0, 0},
		{"partly paid", `{"refunded_taxes":22000}`, 50_000, 0, 28_000, 78_000},
		{"booked outside the panel", `{"refunded_taxes":22000,"cancellation_only":true}`, 0, 22_000, 0, 78_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runInTx(t, func(tx *gorm.DB) {
				client := seedClient(t, tx)
				target, issuance := seedTaxedClientSale(t, tx, client.ID)
				if tt.paid > 0 {
					if rec := callCreateClientPayment(t, tx, clientPaymentBody(client.ID, tt.paid)); rec.Code != http.StatusCreated {
						t.Fatalf("client payment status = %d (body: %s)", rec.Code, rec.Body.String())
					}
				}

				if rec := callCancel(tx, issuance.ID, issuance.IssuerID, tt.body); rec.Code != http.StatusOK {
					t.Fatalf("cancel status = %d (body: %s)", rec.Code, rec.Body.String())
				}

				if got := creditOf(t, tx, client.ID); got != tt.wantCredit {
					t.Errorf("credit = %d, want %d", got, tt.wantCredit)
				}
				today := spDay(t, 0)
				issued := time.Now().AddDate(0, 0, -20).Format("2006-01-02")
				listed := findSale(callGetSales(t, tx, "date_from="+issued+"&date_to="+today), target.ID)
				if listed == nil {
					t.Fatal("the cancelled sale is not listed")
				}
				if listed.BalanceCents != tt.wantOwed || listed.CancellationFeeCents != tt.wantFee {
					t.Errorf("balance %d fee %d, want %d / %d", listed.BalanceCents, listed.CancellationFeeCents, tt.wantOwed, tt.wantFee)
				}

				// Reverting brings the whole price back, with nothing retained.
				if rec := callUncancel(tx, issuance.ID, issuance.IssuerID); rec.Code != http.StatusOK {
					t.Fatalf("uncancel status = %d (body: %s)", rec.Code, rec.Body.String())
				}
				if got := creditOf(t, tx, client.ID); got != 0 {
					t.Errorf("credit after the revert = %d, want 0", got)
				}
				if got := paidCentsOf(t, tx, target.ID); got != tt.paid {
					t.Errorf("paid after the revert = %d, want %d", got, tt.paid)
				}
			})
		})
	}
}
