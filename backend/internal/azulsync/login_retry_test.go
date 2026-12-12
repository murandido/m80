package azulsync

import (
	"context"
	"testing"
	"time"

	"github.com/murandido/m-80-backend/internal/data"
	"github.com/murandido/m-80-backend/internal/promotion"
	"gorm.io/gorm"
)

// A connect interrupted by something outside the account (edge block, full queue, service down)
// is retried by the loop on its own, one account at a time; a refused password never is.

func TestMarkConnectInterruptedSchedulesARetry(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "")
		blocked := &promotion.AzulLoginError{Reason: promotion.AzulLoginReasonBlocked}

		before := time.Now()
		if err := MarkConnectInterrupted(tx, account.ID, blocked); err != nil {
			t.Fatalf("MarkConnectInterrupted: %v", err)
		}
		state := stateOf(t, tx, account.ID)
		if state.LoginRetryAt == nil {
			t.Fatal("login_retry_at is nil, want a scheduled retry")
		}
		if got := state.LoginRetryAt.Sub(before); got < LoginRetryDelay-time.Minute || got > LoginRetryDelay+time.Minute {
			t.Errorf("retry in %v, want about %v", got, LoginRetryDelay)
		}
	})
}

func TestMarkConnectInterruptedDoesNotRetryADisabledLogin(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "")
		disabled := &promotion.AzulLoginError{Reason: promotion.AzulLoginReasonDisabled}

		if err := MarkConnectInterrupted(tx, account.ID, disabled); err != nil {
			t.Fatalf("MarkConnectInterrupted: %v", err)
		}
		if got := stateOf(t, tx, account.ID).LoginRetryAt; got != nil {
			t.Errorf("login_retry_at = %v, want nil", got)
		}
	})
}

func TestRefusedPasswordAndConnectClearTheRetry(t *testing.T) {
	for name, mark := range map[string]func(*gorm.DB, string) error{
		"refused password": func(tx *gorm.DB, id string) error {
			return MarkLoginFailure(tx, id, &promotion.AzulLoginError{Reason: promotion.AzulLoginReasonCredentials})
		},
		"connected": MarkConnected,
	} {
		t.Run(name, func(t *testing.T) {
			runInTx(t, func(tx *gorm.DB) {
				account := seedAccount(t, tx, "")
				due := time.Now()
				mustCreate(t, tx, &data.AzulSyncState{AccountID: account.ID, State: data.AzulSyncNeedsReconnect, LoginRetryAt: &due})

				if err := mark(tx, account.ID); err != nil {
					t.Fatalf("mark: %v", err)
				}
				if got := stateOf(t, tx, account.ID).LoginRetryAt; got != nil {
					t.Errorf("login_retry_at = %v, want nil", got)
				}
			})
		})
	}
}

func TestRetryInterruptedLoginStartsOneDueAccountAndWaitsTheGap(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		now := time.Now()
		older, newer := now.Add(-2*time.Hour), now.Add(-time.Hour)
		future := now.Add(time.Hour)

		first := seedAccount(t, tx, "")
		withCredentials(t, tx, first)
		mustCreate(t, tx, &data.AzulSyncState{AccountID: first.ID, State: data.AzulSyncNeedsReconnect, LoginRetryAt: &older})
		second := seedAccount(t, tx, "")
		withCredentials(t, tx, second)
		mustCreate(t, tx, &data.AzulSyncState{AccountID: second.ID, State: data.AzulSyncPending, LoginRetryAt: &newer})
		notYet := seedAccount(t, tx, "")
		withCredentials(t, tx, notYet)
		mustCreate(t, tx, &data.AzulSyncState{AccountID: notYet.ID, State: data.AzulSyncNeedsReconnect, LoginRetryAt: &future})
		noCredentials := seedAccount(t, tx, "")
		mustCreate(t, tx, &data.AzulSyncState{AccountID: noCredentials.ID, State: data.AzulSyncNeedsReconnect, LoginRetryAt: &older})

		starter := &countingStarter{}
		loop := NewLoop(tx, &fakeReader{}, starter, 0)
		clock := now
		loop.now = func() time.Time { return clock }

		loop.retryInterruptedLogin(context.Background())
		loop.retryInterruptedLogin(context.Background()) // inside the gap: nothing
		if len(starter.starts) != 1 || starter.starts[0] != first.ID {
			t.Fatalf("starts = %v, want only the longest-waiting account %s", starter.starts, first.ID)
		}

		// The fake starter records nothing, so the first account is still due; once it is
		// handled, the next pass after the gap takes the second one.
		if err := clearLoginRetry(tx, first.ID); err != nil {
			t.Fatalf("clearLoginRetry: %v", err)
		}
		clock = now.Add(autoLoginGap)
		loop.retryInterruptedLogin(context.Background())
		if len(starter.starts) != 2 || starter.starts[1] != second.ID {
			t.Errorf("starts = %v, want the second account after the gap", starter.starts)
		}
	})
}

func TestRetryInterruptedLoginDropsAnAccountItCannotLogIn(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "")
		withCredentials(t, tx, account)
		due := time.Now().Add(-time.Minute)
		mustCreate(t, tx, &data.AzulSyncState{AccountID: account.ID, State: data.AzulSyncNeedsReconnect, LoginRetryAt: &due})

		loop := NewLoop(tx, &fakeReader{}, refusingStarter{err: ErrMissingCredentials}, 0)
		loop.retryInterruptedLogin(context.Background())

		if got := stateOf(t, tx, account.ID).LoginRetryAt; got != nil {
			t.Errorf("login_retry_at = %v, want nil after Start refused for lack of credentials", got)
		}
	})
}

type refusingStarter struct{ err error }

func (r refusingStarter) Start(context.Context, string) error { return r.err }
