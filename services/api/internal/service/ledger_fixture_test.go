package service

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/testsupport"
)

// installLedgerSchema adds the credit ledger to an isolated test schema and folds any
// wallets or reservations the fixture inserted directly into credit lots.
func installLedgerSchema(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	sql, err := testsupport.LedgerSchemaSQL()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = pool.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, testsupport.AdoptLegacySQL); err != nil {
		t.Fatal(err)
	}
}
