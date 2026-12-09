package main

import (
	"context"
	"testing"
)

func TestExpireDueCreditLotsClosesOnlyDueLots(t *testing.T) {
	pool := productTestDatabase(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO wallets(user_id,compute_balance,frozen_compute) VALUES (501,0,0)`); err != nil {
		t.Fatal(err)
	}
	var due, later int64
	if err := pool.QueryRow(ctx, `SELECT lot_id FROM ledger_grant(501,40,'signup_bonus',now()+interval '1 hour',NULL,'signup_bonus','user','501','test')`).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT lot_id FROM ledger_grant(501,60,'package',now()+interval '30 days',NULL,'online_recharge','order','o','test')`).Scan(&later); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE credit_lots SET expires_at=now()-interval '1 second' WHERE id=$1`, due); err != nil {
		t.Fatal(err)
	}
	n, err := expireDueCreditLots(ctx, pool, 1)
	if err != nil || n != 1 {
		t.Fatalf("expired %d lots, err=%v", n, err)
	}
	var status string
	var balance, expiredTx float64
	if err := pool.QueryRow(ctx, `SELECT status FROM credit_lots WHERE id=$1`, due).Scan(&status); err != nil || status != "expired" {
		t.Fatalf("due lot status = %s, %v", status, err)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM credit_lots WHERE id=$1`, later).Scan(&status); err != nil || status != "active" {
		t.Fatalf("later lot status = %s, %v", status, err)
	}
	if err := pool.QueryRow(ctx, `SELECT compute_balance::float8 FROM wallets WHERE user_id=501`).Scan(&balance); err != nil || balance != 60 {
		t.Fatalf("balance = %v, %v", balance, err)
	}
	if err := pool.QueryRow(ctx, `SELECT amount::float8 FROM wallet_transactions WHERE user_id=501 AND type='credit_expire'`).Scan(&expiredTx); err != nil || expiredTx != 40 {
		t.Fatalf("expiry transaction = %v, %v", expiredTx, err)
	}
	// Running again finds nothing new.
	if n, err := expireDueCreditLots(ctx, pool, 10); err != nil || n != 0 {
		t.Fatalf("second run expired %d, err=%v", n, err)
	}
	if len(periodicJobs()) == 0 || periodicJobs()[0].TaskType != TypeCreditExpire {
		t.Fatal("credit expiry job not registered")
	}
}
