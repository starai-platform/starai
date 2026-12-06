// Package testsupport holds helpers shared by database-backed tests.
package testsupport

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)


// LedgerSchemaSQL returns the credit ledger migration, prefixed with the minimal tables it
// depends on, so that tests using an isolated schema with hand-made tables can install it.
func LedgerSchemaSQL() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("cannot locate testsupport source")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "infra", "migrations", "156_credit_lots.up.sql")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return LedgerPrerequisitesSQL + "\n" + string(raw), nil
}

// LedgerPrerequisitesSQL creates what the ledger migration expects when a test schema only
// has hand-made wallet tables: a wallet transaction table and a unique freeze id.
const LedgerPrerequisitesSQL = `
CREATE TABLE IF NOT EXISTS wallet_transactions (
  id BIGSERIAL PRIMARY KEY, user_id BIGINT, type TEXT, direction TEXT, amount NUMERIC,
  balance_after NUMERIC, ref_type TEXT, ref_id TEXT, remark TEXT, created_at TIMESTAMPTZ DEFAULT now());
DO $$ BEGIN
  ALTER TABLE balance_freezes ADD CONSTRAINT balance_freezes_id_ledger_uniq UNIQUE (id);
EXCEPTION WHEN others THEN NULL;
END $$;
`

// AdoptLegacySQL folds wallets and reservations written directly by a fixture into the
// credit lots, so the ledger functions see the same balances.
const AdoptLegacySQL = `SELECT ledger_adopt_legacy(user_id) FROM wallets`
