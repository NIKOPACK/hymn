// Package budget evaluates monthly model spend and RPM quotas with fail-closed enforcement.
package budget

import (
	"errors"
	"math"
	"time"
)

// ErrBudgetExceeded indicates the team's monthly budget or RPM limit has been reached.
var ErrBudgetExceeded = errors.New("budget: team model budget or RPM limit exceeded")

// Status represents the evaluated monthly budget & RPM state for a team.
type Status struct {
	UsedCents   int64
	LimitCents  int32
	PercentUsed float64
	CurrentRPM  int64
	RPMLimit    int32
	State       string // "ok" | "warning" | "exceeded"
	MonthStart  time.Time
}

// MonthStartUTC returns the first instant of the UTC calendar month for now.
func MonthStartUTC(now time.Time) time.Time {
	u := now.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Evaluate computes the team's budget status ("ok", "warning" at >=80%, "exceeded" at >=100% or RPM >= limit).
func Evaluate(usedCents int64, limitCents int32, currentRPM int64, rpmLimit int32, monthStart time.Time) Status {
	pct := 0.0
	if limitCents > 0 {
		pct = math.Round((float64(usedCents)*100.0/float64(limitCents))*10) / 10
	}

	state := "ok"
	if (limitCents > 0 && usedCents >= int64(limitCents)) || (rpmLimit > 0 && currentRPM >= int64(rpmLimit)) {
		state = "exceeded"
	} else if limitCents > 0 && usedCents*100 >= int64(limitCents)*80 {
		state = "warning"
	}

	return Status{
		UsedCents:   usedCents,
		LimitCents:  limitCents,
		PercentUsed: pct,
		CurrentRPM:  currentRPM,
		RPMLimit:    rpmLimit,
		State:       state,
		MonthStart:  monthStart,
	}
}

// CheckBeforeRecord enforces fail-closed monthly budget and RPM limits before recording a new usage event.
func CheckBeforeRecord(usedCents int64, addCents int32, limitCents int32, currentRPM int64, rpmLimit int32) error {
	if rpmLimit > 0 && currentRPM >= int64(rpmLimit) {
		return ErrBudgetExceeded
	}
	if limitCents > 0 && (usedCents >= int64(limitCents) || usedCents+int64(addCents) > int64(limitCents)) {
		return ErrBudgetExceeded
	}
	return nil
}
