package billing

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestSettlementChargesActualAboveReservation(t *testing.T) {
	balance, frozen := settlementWalletValues(100, 20, 10, 35)
	if balance != 65 {
		t.Fatalf("balance = %v, want 65", balance)
	}
	if frozen != 10 {
		t.Fatalf("frozen = %v, want 10", frozen)
	}
}

func TestMoneyMutationsRejectNonFiniteBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	for _, amount := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for name, mutate := range map[string]func() error{
			"freeze":      func() error { return service.Freeze(context.Background(), 1, amount, "task", "1") },
			"charge":      func() error { return service.Charge(context.Background(), 1, 5, amount, "task", "1", "test", "test") },
			"credit":      func() error { return service.Credit(context.Background(), 1, amount, "test", "test", "1", "test") },
			"cash credit": func() error { return service.CreditCash(context.Background(), 1, amount, "test", "test", "1", "test") },
			"cash debit":  func() error { return service.DebitCash(context.Background(), 1, amount, "test", "test", "1", "test") },
			"adjust":      func() error { return service.AdjustBalance(context.Background(), 1, amount, "test") },
		} {
			if err := mutate(); !errors.Is(err, ErrInvalidAmount) {
				t.Fatalf("%s accepted nonfinite amount %v: %v", name, amount, err)
			}
		}
	}
}

func TestSettlementReleasesCompleteDuplicateReservation(t *testing.T) {
	balance, frozen := settlementWalletValues(100, 25, 20, 8)
	if balance != 92 || frozen != 5 {
		t.Fatalf("balance/frozen = %v/%v, want 92/5", balance, frozen)
	}
}

func TestSettlementNeverCreditsNegativeActualCost(t *testing.T) {
	balance, frozen := settlementWalletValues(100, 10, 10, -5)
	if balance != 100 || frozen != 0 {
		t.Fatalf("balance/frozen = %v/%v, want 100/0", balance, frozen)
	}
}

func TestSettlementDeductsConfiguredChatCost(t *testing.T) {
	const balance = 100.0
	const reserved = 2.0
	const configuredCost = 7.19
	nextBalance, frozen := settlementWalletValues(balance, reserved, reserved, configuredCost)
	if math.Abs(nextBalance-(balance-configuredCost)) > 0.0000001 || frozen != 0 {
		t.Fatalf("balance/frozen = %.6f/%.6f, want %.6f/0", nextBalance, frozen, balance-configuredCost)
	}
}

func TestSettlementPreservesThousandthPrecision(t *testing.T) {
	balance, frozen := settlementWalletValues(10, 0.001, 0.001, 0.001)
	if math.Abs(balance-9.999) > 0.0000001 || math.Abs(frozen) > 0.0000001 {
		t.Fatalf("balance/frozen = %.6f/%.6f, want 9.999000/0", balance, frozen)
	}
}

func TestCashReferralPercentUsesPaidCurrencyAmount(t *testing.T) {
	if got := referralRewardAmount(10, "percent", "cash", 20, 2000); got != 2 {
		t.Fatalf("reward = %v, want 2", got)
	}
}

func TestComputeReferralPercentUsesCreditedAmount(t *testing.T) {
	if got := referralRewardAmount(10, "percent", "compute", 20, 2000); got != 200 {
		t.Fatalf("reward = %v, want 200", got)
	}
}

func TestCreditRejectsNonPositiveAmountBeforeDatabaseAccess(t *testing.T) {
	service := &Service{}
	if err := service.Credit(context.Background(), 1, 0, "test", "test", "1", "test"); err == nil {
		t.Fatal("zero credit was accepted")
	}
	if err := service.Credit(context.Background(), 1, -1, "test", "test", "1", "test"); err == nil {
		t.Fatal("negative credit was accepted")
	}
}
