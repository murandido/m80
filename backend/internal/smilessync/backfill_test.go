package smilessync

import (
	"context"
	"errors"
	"testing"

	"github.com/murandido/m-80-backend/carriers/smiles"
	"gorm.io/gorm"
)

func TestBackfillReadsEvenWhenTheBalanceHasNotMoved(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "refresh-1")
		reader := &fakeReader{
			balances: []int{150000},
			movements: []smiles.Transaction{
				movement(recentDay(-2), 300000, smiles.CodeAccrual, "Product", "Pontos Livelo", "TX-1"),
			},
		}
		guard := NewSessionGuard()
		if err := SyncAccount(context.Background(), tx, reader, guard, account, syncNow()); err != nil {
			t.Fatalf("SyncAccount: %v", err)
		}

		reader.movements = append(reader.movements,
			movement(recentDay(-200), -27400, smiles.CodeRedemption, "Product", "VOO", "IOTFQF"))
		from := parseDay(recentDay(-300))
		stored, err := Backfill(context.Background(), tx, reader, guard, seedReload(t, tx, account.ID), from, syncNow())
		if err != nil {
			t.Fatalf("Backfill: %v", err)
		}
		if stored != 2 || len(linesOf(t, tx, account.ID)) != 2 {
			t.Fatalf("stored %d lines, want 2", stored)
		}
	})
}

func TestBackfillRefusesAStatementShorterThanTheStoredOne(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "refresh-1")
		reader := &fakeReader{
			balances: []int{150000},
			movements: []smiles.Transaction{
				movement(recentDay(-2), 300000, smiles.CodeAccrual, "Product", "Pontos Livelo", "TX-1"),
			},
		}
		guard := NewSessionGuard()
		if err := SyncAccount(context.Background(), tx, reader, guard, account, syncNow()); err != nil {
			t.Fatalf("SyncAccount: %v", err)
		}

		reader.movements = nil
		from := parseDay(recentDay(-300))
		_, err := Backfill(context.Background(), tx, reader, guard, seedReload(t, tx, account.ID), from, syncNow())
		if !errors.Is(err, ErrShortStatement) {
			t.Fatalf("Backfill error = %v, want ErrShortStatement", err)
		}
		if got := len(linesOf(t, tx, account.ID)); got != 1 {
			t.Fatalf("%d lines left, want the stored one untouched", got)
		}
	})
}

func TestBackfillRefusesAnAccountThatDoesNotTrackItsStatement(t *testing.T) {
	runInTx(t, func(tx *gorm.DB) {
		account := seedAccount(t, tx, "refresh-1")
		account.TracksStatement = false
		reader := &fakeReader{balances: []int{150000}}

		_, err := Backfill(context.Background(), tx, reader, NewSessionGuard(), account, parseDay(recentDay(-300)), syncNow())
		if !errors.Is(err, ErrStatementNotTracked) {
			t.Fatalf("Backfill error = %v, want ErrStatementNotTracked", err)
		}
		if reader.refreshCalls != 0 {
			t.Fatal("the session was spent on a refused backfill")
		}
	})
}
