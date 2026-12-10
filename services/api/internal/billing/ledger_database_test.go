package billing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests exercise the credit ledger against a fully migrated database. Each test
// works on its own freshly created user, so they never touch existing accounts.

var ledgerUserSeq atomic.Int64

func ledgerTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set LEDGER_TEST_DATABASE_URL to a migrated test database for credit ledger checks")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func ledgerTestUser(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	ctx := context.Background()
	n := ledgerUserSeq.Add(1)
	code := fmt.Sprintf("%06d", (time.Now().UnixNano()/1000+n*7919)%900000+100000)
	var id int64
	err := pool.QueryRow(ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		fmt.Sprintf("ledger-%d-%d", time.Now().UnixNano(), n), code).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1)`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

type lotState struct {
	Source    string
	Remaining float64
	Frozen    float64
	Status    string
}

func lotByID(t *testing.T, pool *pgxpool.Pool, id int64) lotState {
	t.Helper()
	var l lotState
	if err := pool.QueryRow(context.Background(),
		`SELECT source, remaining::float8, frozen::float8, status FROM credit_lots WHERE id=$1`, id,
	).Scan(&l.Source, &l.Remaining, &l.Frozen, &l.Status); err != nil {
		t.Fatal(err)
	}
	return l
}

func generalLot(t *testing.T, pool *pgxpool.Pool, user int64) (int64, float64) {
	t.Helper()
	var id int64
	var remaining float64
	if err := pool.QueryRow(context.Background(),
		`SELECT id, remaining::float8 FROM credit_lots WHERE user_id=$1 AND source='balance'`, user,
	).Scan(&id, &remaining); err != nil {
		t.Fatal(err)
	}
	return id, remaining
}

func grantLot(t *testing.T, s *Service, user int64, amount float64, source string, expires *time.Time, key string) int64 {
	t.Helper()
	res, err := s.Grant(context.Background(), GrantInput{
		UserID: user, Amount: amount, Source: source, ExpiresAt: expires, NoExpiry: expires == nil,
		GrantKey: key, TxType: "test_grant", RefType: "test", RefID: fmt.Sprint(user), Remark: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return res.LotID
}

func in(d time.Duration) *time.Time {
	at := time.Now().Add(d)
	return &at
}

// assertLedgerConsistent checks the invariants every ledger operation must keep.
func assertLedgerConsistent(t *testing.T, pool *pgxpool.Pool, user int64) {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(context.Background(), `
		SELECT
		  ABS(w.compute_balance - COALESCE((SELECT SUM(remaining+frozen) FROM credit_lots WHERE user_id=$1),0)) < 0.000001
		  AND ABS(w.frozen_compute - COALESCE((SELECT SUM(frozen) FROM credit_lots WHERE user_id=$1),0)) < 0.000001
		  AND ABS(COALESCE((SELECT SUM(frozen) FROM credit_lots WHERE user_id=$1),0)
		        - COALESCE((SELECT SUM(amount) FROM balance_freezes WHERE user_id=$1 AND status='frozen'),0)) < 0.000001
		  AND ABS(COALESCE((SELECT SUM(a.amount) FROM balance_freeze_allocations a JOIN balance_freezes f ON f.id=a.freeze_id WHERE f.user_id=$1),0)
		        - COALESCE((SELECT SUM(amount) FROM balance_freezes WHERE user_id=$1 AND status='frozen'),0)) < 0.000001
		  AND ABS(w.compute_balance - COALESCE((SELECT balance_after FROM wallet_transactions WHERE user_id=$1 ORDER BY id DESC LIMIT 1), 0)) < 0.000001
		FROM wallets w WHERE w.user_id=$1`, user).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("ledger invariants broken for user %d", user)
	}
}

func wallet(t *testing.T, s *Service, user int64) (float64, float64) {
	t.Helper()
	balance, frozen, err := s.GetWallet(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	return balance, frozen
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.000001 }

func TestLedgerGrantUsesConfiguredExpiryAndIsIdempotent(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)

	// Signup bonus: default expiry from credit_lot_expiry_days (30 days).
	if err := s.Credit(ctx, user, 150, "signup_bonus", "user", fmt.Sprint(user), "注册赠送算力"); err != nil {
		t.Fatal(err)
	}
	var source string
	var expires time.Time
	if err := pool.QueryRow(ctx, `SELECT source, expires_at FROM credit_lots WHERE user_id=$1`, user).Scan(&source, &expires); err != nil {
		t.Fatal(err)
	}
	if source != SourceSignupBonus || math.Abs(time.Until(expires).Hours()-30*24) > 1 {
		t.Fatalf("signup lot = %s expiring %v, want signup_bonus in 30 days", source, expires)
	}
	if b, _ := wallet(t, s, user); !near(b, 150) {
		t.Fatalf("balance = %v, want 150", b)
	}

	// A repeated grant key only takes effect once.
	first, err := s.Grant(ctx, GrantInput{UserID: user, Amount: 100, Source: SourcePackage, GrantKey: fmt.Sprintf("order:test-%d", user), TxType: "online_recharge"})
	if err != nil || !first.Created {
		t.Fatalf("first grant = %+v, %v", first, err)
	}
	second, err := s.Grant(ctx, GrantInput{UserID: user, Amount: 100, Source: SourcePackage, GrantKey: fmt.Sprintf("order:test-%d", user), TxType: "online_recharge"})
	if err != nil || second.Created || second.LotID != first.LotID {
		t.Fatalf("duplicate grant = %+v, %v", second, err)
	}
	if b, _ := wallet(t, s, user); !near(b, 250) {
		t.Fatalf("balance after duplicate grant = %v, want 250", b)
	}
	// The package lot uses the 180-day default.
	if err := pool.QueryRow(ctx, `SELECT expires_at FROM credit_lots WHERE id=$1`, first.LotID).Scan(&expires); err != nil {
		t.Fatal(err)
	}
	if math.Abs(time.Until(expires).Hours()-180*24) > 1 {
		t.Fatalf("package lot expires %v, want in 180 days", expires)
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerConsumptionOrder(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()

	// Subscription lots go first even when another lot expires sooner.
	user := ledgerTestUser(t, pool)
	sub := grantLot(t, s, user, 100, SourceSubscription, in(30*24*time.Hour), "")
	pkg := grantLot(t, s, user, 500, SourcePackage, in(24*time.Hour), "")
	if err := s.Freeze(ctx, user, 150, "task", "order-1"); err != nil {
		t.Fatal(err)
	}
	if a, b := lotByID(t, pool, sub), lotByID(t, pool, pkg); !near(a.Frozen, 100) || !near(b.Frozen, 50) || !near(b.Remaining, 450) {
		t.Fatalf("subscription first: sub=%+v pkg=%+v", a, b)
	}
	assertLedgerConsistent(t, pool, user)

	// Among non-subscription lots, the one expiring first is used first; lots that never
	// expire come last.
	user2 := ledgerTestUser(t, pool)
	never := grantLot(t, s, user2, 50, SourceCard, nil, "")
	later := grantLot(t, s, user2, 50, SourcePackage, in(60*24*time.Hour), "")
	sooner := grantLot(t, s, user2, 50, SourcePackage, in(30*24*time.Hour), "")
	if err := s.Freeze(ctx, user2, 30, "task", "order-2"); err != nil {
		t.Fatal(err)
	}
	if l := lotByID(t, pool, sooner); !near(l.Frozen, 30) {
		t.Fatalf("sooner lot not used first: %+v", l)
	}
	if lotByID(t, pool, later).Frozen != 0 || lotByID(t, pool, never).Frozen != 0 {
		t.Fatal("later or never-expiring lot used before the sooner one")
	}

	// A lot past its expiry is skipped even before the expiry job runs.
	user3 := ledgerTestUser(t, pool)
	stale := grantLot(t, s, user3, 100, SourcePackage, in(time.Hour), "")
	fresh := grantLot(t, s, user3, 100, SourcePackage, in(48*time.Hour), "")
	if _, err := pool.Exec(ctx, `UPDATE credit_lots SET expires_at=now()-interval '1 minute' WHERE id=$1`, stale); err != nil {
		t.Fatal(err)
	}
	if err := s.Freeze(ctx, user3, 40, "task", "order-3"); err != nil {
		t.Fatal(err)
	}
	if lotByID(t, pool, stale).Frozen != 0 || !near(lotByID(t, pool, fresh).Frozen, 40) {
		t.Fatal("expired lot was used")
	}
	if err := s.Freeze(ctx, user3, 100, "task", "order-4"); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("expired credits counted as available: %v", err)
	}
}

func TestLedgerFreezeIsAtomicUnderConcurrency(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	grantLot(t, s, user, 100, SourcePackage, in(24*time.Hour), "")
	var wg sync.WaitGroup
	var ok, insufficient atomic.Int32
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			err := s.Freeze(ctx, user, 80, "task", fmt.Sprintf("race-%d", i))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, ErrInsufficientBalance):
				insufficient.Add(1)
			default:
				t.Error(err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if ok.Load() != 1 || insufficient.Load() != 1 {
		t.Fatalf("concurrent freezes: ok=%d insufficient=%d, want 1/1", ok.Load(), insufficient.Load())
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerAdjustSettleAndRelease(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	a := grantLot(t, s, user, 100, SourceSubscription, in(30*24*time.Hour), "")
	b := grantLot(t, s, user, 500, SourcePackage, in(180*24*time.Hour), "")

	// Lowering a hold returns the excess from the lot used last.
	if err := s.Freeze(ctx, user, 150, "task", "adjust"); err != nil {
		t.Fatal(err)
	}
	if err := s.Freeze(ctx, user, 120, "task", "adjust"); err != nil {
		t.Fatal(err)
	}
	if la, lb := lotByID(t, pool, a), lotByID(t, pool, b); !near(la.Frozen, 100) || !near(lb.Frozen, 20) || !near(lb.Remaining, 480) {
		t.Fatalf("after lowering hold: a=%+v b=%+v", la, lb)
	}
	// Raising it again takes from the next lot in order.
	if err := s.Freeze(ctx, user, 150, "task", "adjust"); err != nil {
		t.Fatal(err)
	}
	if lb := lotByID(t, pool, b); !near(lb.Frozen, 50) {
		t.Fatalf("after raising hold: b=%+v", lb)
	}

	// Settling 120 of 150 returns 30 to the last-used lot and consumes the rest.
	if err := s.Charge(ctx, user, 150, 120, "task", "adjust", "video_usage", "test"); err != nil {
		t.Fatal(err)
	}
	if la, lb := lotByID(t, pool, a), lotByID(t, pool, b); la.Remaining != 0 || la.Frozen != 0 || !near(lb.Remaining, 480) || lb.Frozen != 0 {
		t.Fatalf("after settle: a=%+v b=%+v", la, lb)
	}
	var charged float64
	if err := pool.QueryRow(ctx, `SELECT amount::float8 FROM wallet_transactions WHERE user_id=$1 AND ref_id='adjust' AND direction='out'`, user).Scan(&charged); err != nil || !near(charged, 120) {
		t.Fatalf("usage transaction = %v, %v", charged, err)
	}

	// A failed task releases everything back to the lots it came from.
	if err := s.Freeze(ctx, user, 50, "task", "fail"); err != nil {
		t.Fatal(err)
	}
	if err := s.Unfreeze(ctx, user, 50, "task", "fail"); err != nil {
		t.Fatal(err)
	}
	if lb := lotByID(t, pool, b); !near(lb.Remaining, 480) || lb.Frozen != 0 {
		t.Fatalf("after release: b=%+v", lb)
	}
	if bal, frz := wallet(t, s, user); !near(bal, 480) || frz != 0 {
		t.Fatalf("wallet = %v/%v, want 480/0", bal, frz)
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerRedirectsReturnsFromExpiredLots(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()

	// With an active subscription, credits returned to an expired lot go to the current
	// subscription lot.
	user := ledgerTestUser(t, pool)
	pkg := grantLot(t, s, user, 100, SourcePackage, in(time.Hour), "")
	if err := s.Freeze(ctx, user, 100, "task", "redirect-sub"); err != nil {
		t.Fatal(err)
	}
	sub := grantLot(t, s, user, 300, SourceSubscription, in(30*24*time.Hour), "")
	if _, err := pool.Exec(ctx, `UPDATE credit_lots SET expires_at=now()-interval '1 minute' WHERE id=$1`, pkg); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExpireDueLots(ctx, 50); err != nil || n < 1 {
		t.Fatalf("expire job = %d, %v", n, err)
	}
	if l := lotByID(t, pool, pkg); l.Status != "expired" || !near(l.Frozen, 100) {
		t.Fatalf("expiry touched locked credits: %+v", l)
	}
	if err := s.Charge(ctx, user, 100, 70, "task", "redirect-sub", "video_usage", "test"); err != nil {
		t.Fatal(err)
	}
	if l := lotByID(t, pool, sub); !near(l.Remaining, 330) {
		t.Fatalf("surplus not redirected to subscription: %+v", l)
	}
	var redirected float64
	if err := pool.QueryRow(ctx, `SELECT amount::float8 FROM credit_lot_movements WHERE lot_id=$1 AND kind='redirect' AND related_lot_id=$2`, pkg, sub).Scan(&redirected); err != nil || !near(redirected, 30) {
		t.Fatalf("redirect movement = %v, %v", redirected, err)
	}
	assertLedgerConsistent(t, pool, user)

	// Without a subscription, they go to the general balance lot.
	user2 := ledgerTestUser(t, pool)
	pkg2 := grantLot(t, s, user2, 50, SourcePackage, in(time.Hour), "")
	if err := s.Freeze(ctx, user2, 50, "task", "redirect-balance"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE credit_lots SET expires_at=now()-interval '1 minute' WHERE id=$1`, pkg2); err != nil {
		t.Fatal(err)
	}
	if err := s.Unfreeze(ctx, user2, 50, "task", "redirect-balance"); err != nil {
		t.Fatal(err)
	}
	if _, remaining := generalLot(t, pool, user2); !near(remaining, 50) {
		t.Fatalf("general balance lot = %v, want 50", remaining)
	}
	assertLedgerConsistent(t, pool, user2)
}

func TestLedgerOverchargeUsesOtherLotsThenDebtAndGrantRepays(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	a := grantLot(t, s, user, 10, SourceSubscription, in(24*time.Hour), "")
	b := grantLot(t, s, user, 100, SourcePackage, in(48*time.Hour), "")
	if err := s.Freeze(ctx, user, 10, "chat", "over-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Charge(ctx, user, 10, 15, "chat", "over-1", "chat_usage", "test"); err != nil {
		t.Fatal(err)
	}
	if la, lb := lotByID(t, pool, a), lotByID(t, pool, b); la.Remaining != 0 || !near(lb.Remaining, 95) {
		t.Fatalf("overage not taken from next lot: a=%+v b=%+v", la, lb)
	}

	// All credits exhausted: the shortfall becomes debt on the general balance lot.
	if err := s.Freeze(ctx, user, 95, "chat", "over-2"); err != nil {
		t.Fatal(err)
	}
	if err := s.Charge(ctx, user, 95, 100, "chat", "over-2", "chat_usage", "test"); err != nil {
		t.Fatal(err)
	}
	if _, remaining := generalLot(t, pool, user); !near(remaining, -5) {
		t.Fatalf("debt = %v, want -5", remaining)
	}
	if bal, _ := wallet(t, s, user); !near(bal, -5) {
		t.Fatalf("balance = %v, want -5", bal)
	}
	if err := s.Freeze(ctx, user, 1, "chat", "over-3"); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("freeze with debt = %v, want insufficient", err)
	}

	// The next grant repays the debt first.
	newLot := grantLot(t, s, user, 100, SourcePackage, in(180*24*time.Hour), "")
	if _, remaining := generalLot(t, pool, user); remaining != 0 {
		t.Fatalf("debt after grant = %v, want 0", remaining)
	}
	if l := lotByID(t, pool, newLot); !near(l.Remaining, 95) {
		t.Fatalf("new lot = %+v, want 95 remaining", l)
	}
	summary, err := s.Summary(ctx, user)
	if err != nil || !near(summary.Available, 95) || summary.Debt != 0 {
		t.Fatalf("summary = %+v, %v", summary, err)
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerDirectDebitAndAdminAdjust(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	grantLot(t, s, user, 20, SourcePackage, in(24*time.Hour), "")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DebitTx(ctx, tx, user, 30, false, "gallery_paid_clone", "gallery", "x", "test"); !errors.Is(err, ErrInsufficientBalance) {
		t.Fatalf("debit beyond balance = %v", err)
	}
	_ = tx.Rollback(ctx)
	if bal, _ := wallet(t, s, user); !near(bal, 20) {
		t.Fatalf("failed debit changed balance to %v", bal)
	}

	// Admin credit with an expiry creates its own lot; without one it goes to the general lot.
	expires := time.Now().Add(7 * 24 * time.Hour)
	if err := s.AdjustBalanceWithExpiry(ctx, user, 200, "test", &expires); err != nil {
		t.Fatal(err)
	}
	var adminExpiry time.Time
	if err := pool.QueryRow(ctx, `SELECT expires_at FROM credit_lots WHERE user_id=$1 AND source='admin'`, user).Scan(&adminExpiry); err != nil || math.Abs(adminExpiry.Sub(expires).Seconds()) > 1 {
		t.Fatalf("admin lot expiry = %v, %v", adminExpiry, err)
	}
	if err := s.AdjustBalance(ctx, user, 30, "test"); err != nil {
		t.Fatal(err)
	}
	if _, remaining := generalLot(t, pool, user); !near(remaining, 30) {
		t.Fatalf("general lot = %v, want 30", remaining)
	}
	// Negative adjustments are charged directly and may create debt.
	if err := s.AdjustBalance(ctx, user, -300, "test"); err != nil {
		t.Fatal(err)
	}
	if bal, _ := wallet(t, s, user); !near(bal, -50) {
		t.Fatalf("balance after negative adjust = %v, want -50", bal)
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerExpireAndVoid(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	bonus := grantLot(t, s, user, 40, SourceSignupBonus, in(time.Hour), "")
	sub := grantLot(t, s, user, 300, SourceSubscription, in(30*24*time.Hour), "")
	if _, err := pool.Exec(ctx, `UPDATE credit_lots SET expires_at=now()-interval '1 second' WHERE id=$1`, bonus); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ExpireDueLots(ctx, 50); err != nil {
		t.Fatal(err)
	}
	if l := lotByID(t, pool, bonus); l.Status != "expired" || l.Remaining != 0 {
		t.Fatalf("bonus lot = %+v", l)
	}
	var expired float64
	if err := pool.QueryRow(ctx, `SELECT amount::float8 FROM wallet_transactions WHERE user_id=$1 AND type='credit_expire'`, user).Scan(&expired); err != nil || !near(expired, 40) {
		t.Fatalf("expiry transaction = %v, %v", expired, err)
	}

	// Voiding clears only the unlocked part; the locked part waits for the task.
	if err := s.Freeze(ctx, user, 50, "task", "void"); err != nil {
		t.Fatal(err)
	}
	removed, err := s.VoidLot(ctx, sub, "subscription ended")
	if err != nil || !near(removed, 250) {
		t.Fatalf("void removed %v, %v", removed, err)
	}
	if l := lotByID(t, pool, sub); l.Status != "voided" || !near(l.Frozen, 50) {
		t.Fatalf("voided lot = %+v", l)
	}
	if err := s.Unfreeze(ctx, user, 50, "task", "void"); err != nil {
		t.Fatal(err)
	}
	if _, remaining := generalLot(t, pool, user); !near(remaining, 50) {
		t.Fatalf("returned credits = %v, want 50 in general lot", remaining)
	}
	// Closing again is a no-op.
	if removed, err := s.VoidLot(ctx, sub, "again"); err != nil || removed != 0 {
		t.Fatalf("second void = %v, %v", removed, err)
	}
	assertLedgerConsistent(t, pool, user)
}

func TestLedgerSummaryAndMismatchDetection(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	grantLot(t, s, user, 40, SourceSignupBonus, in(72*time.Hour), "")
	grantLot(t, s, user, 100, SourcePackage, in(180*24*time.Hour), "")
	summary, err := s.Summary(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if !near(summary.Available, 140) || !near(summary.NextExpiryValue, 40) || summary.NextExpiry == nil ||
		math.Abs(time.Until(*summary.NextExpiry).Hours()-72) > 1 || !near(summary.BySource[SourcePackage], 100) {
		t.Fatalf("summary = %+v", summary)
	}

	before, err := s.CountLedgerMismatches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE wallets SET compute_balance=compute_balance+1 WHERE user_id=$1`, user); err != nil {
		t.Fatal(err)
	}
	after, err := s.CountLedgerMismatches(ctx)
	if err != nil || after != before+1 {
		t.Fatalf("mismatches before=%d after=%d err=%v", before, after, err)
	}
	if _, err := pool.Exec(ctx, `SELECT ledger_sync_wallet($1)`, user); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerConcurrentFreezeAndSettleStress(t *testing.T) {
	pool := ledgerTestPool(t)
	s := New(pool)
	ctx := context.Background()
	user := ledgerTestUser(t, pool)
	grantLot(t, s, user, 60, SourceSubscription, in(24*time.Hour), "")
	grantLot(t, s, user, 60, SourcePackage, in(48*time.Hour), "")
	grantLot(t, s, user, 60, SourceCard, nil, "")
	// 20 tasks each reserve 10 (200 > 180 available) and settle for 7 or release.
	var wg sync.WaitGroup
	var charged atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ref := fmt.Sprintf("stress-%d", i)
			if err := s.Freeze(ctx, user, 10, "task", ref); err != nil {
				if !errors.Is(err, ErrInsufficientBalance) {
					t.Error(err)
				}
				return
			}
			if i%3 == 0 {
				if err := s.Unfreeze(ctx, user, 10, "task", ref); err != nil {
					t.Error(err)
				}
				return
			}
			if err := s.Charge(ctx, user, 10, 7, "task", ref, "image_usage", "stress"); err != nil {
				t.Error(err)
				return
			}
			charged.Add(7)
		}(i)
	}
	wg.Wait()
	if bal, frz := wallet(t, s, user); !near(bal, 180-float64(charged.Load())) || frz != 0 || bal < 0 {
		t.Fatalf("wallet = %v/%v after charging %d", bal, frz, charged.Load())
	}
	assertLedgerConsistent(t, pool, user)
}
