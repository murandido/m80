package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/murandido/m-80-backend/internal/access"
	"github.com/murandido/m-80-backend/internal/api/v1/schemas"
	"github.com/murandido/m-80-backend/internal/events"
	"gorm.io/gorm"
)

func callGetClientBalances(t *testing.T, tx *gorm.DB) map[string]int {
	t.Helper()
	handler := NewSaleHandler(tx, events.NewBroker())
	req := withScope(httptest.NewRequest(http.MethodGet, "/sales/clients/balances", nil), access.FullScope())
	rec := httptest.NewRecorder()
	handler.GetClientBalances(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetClientBalances status: got %d (body: %s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []schemas.ClientBalanceResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decoding the balances: %v", err)
	}
	owed := map[string]int{}
	for _, balance := range resp.Data {
		owed[balance.ClientID] = balance.OwedCents
	}
	return owed
}

// The dot turns green only when everything is paid: the balance sums every sale of the
// client, and a payment that covers all of them takes it to zero.
func TestGetClientBalances_SumsEverySaleAndClearsWhenPaid(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		debtor := seedClient(t, tx)
		settled := seedClient(t, tx)
		base := time.Now().AddDate(0, 0, -40) // outside any current-month window on purpose
		seedClientSale(t, tx, debtor.ID, 10_000, base)
		seedClientSale(t, tx, debtor.ID, 5_000, base.Add(time.Hour))
		seedClientSale(t, tx, settled.ID, 7_000, base)

		if rec := callCreateClientPayment(t, tx, clientPaymentBody(settled.ID, 7_000)); rec.Code != http.StatusCreated {
			t.Fatalf("payment status: got %d (body: %s)", rec.Code, rec.Body.String())
		}

		owed := callGetClientBalances(t, tx)
		if owed[debtor.ID] != 15_000 {
			t.Errorf("debtor owes %d, want 15000", owed[debtor.ID])
		}
		if value, listed := owed[settled.ID]; !listed || value != 0 {
			t.Errorf("settled client owes %d (listed=%v), want 0", value, listed)
		}
	})
}

// A client with no sale has nothing to show, so the panel draws no dot for them.
func TestGetClientBalances_OmitsClientsWithoutSales(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		idle := seedClient(t, tx)
		if _, listed := callGetClientBalances(t, tx)[idle.ID]; listed {
			t.Error("a client without sales should not be listed")
		}
	})
}
