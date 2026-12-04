package budget_test

import (
	"errors"
	"testing"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/budget"
)

func TestEvaluateThresholds(t *testing.T) {
	t.Parallel()

	ms := budget.MonthStartUTC(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
	if ms.Day() != 1 || ms.Hour() != 0 {
		t.Fatalf("MonthStartUTC = %v", ms)
	}

	okStatus := budget.Evaluate(500, 1000, 2, 60, ms)
	if okStatus.State != "ok" || okStatus.PercentUsed != 50.0 {
		t.Fatalf("okStatus = %+v", okStatus)
	}

	warnStatus := budget.Evaluate(800, 1000, 2, 60, ms)
	if warnStatus.State != "warning" || warnStatus.PercentUsed != 80.0 {
		t.Fatalf("warnStatus = %+v", warnStatus)
	}

	exceededCost := budget.Evaluate(1000, 1000, 2, 60, ms)
	if exceededCost.State != "exceeded" {
		t.Fatalf("exceededCost = %+v", exceededCost)
	}

	exceededRPM := budget.Evaluate(100, 1000, 60, 60, ms)
	if exceededRPM.State != "exceeded" {
		t.Fatalf("exceededRPM = %+v", exceededRPM)
	}
}

func TestCheckBeforeRecordFailClosed(t *testing.T) {
	t.Parallel()

	if err := budget.CheckBeforeRecord(700, 100, 1000, 5, 10); err != nil {
		t.Fatalf("within budget err = %v", err)
	}
	if err := budget.CheckBeforeRecord(950, 100, 1000, 5, 10); !errors.Is(err, budget.ErrBudgetExceeded) {
		t.Fatalf("would exceed budget err = %v, want ErrBudgetExceeded", err)
	}
	if err := budget.CheckBeforeRecord(100, 10, 1000, 10, 10); !errors.Is(err, budget.ErrBudgetExceeded) {
		t.Fatalf("at RPM limit err = %v, want ErrBudgetExceeded", err)
	}
}
