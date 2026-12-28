package coins

import (
	"testing"
	"time"
)

func TestStreakAndCycleDay(t *testing.T) {
	now := time.Date(2026, 12, 28, 23, 0, 0, 0, nepalTime)
	day := func(back int) string { return nepalDay(now.AddDate(0, 0, -back)) }
	run := func(from, to int) map[string]bool {
		m := map[string]bool{}
		for i := from; i <= to; i++ {
			m[day(i)] = true
		}
		return m
	}
	for _, tc := range []struct {
		name        string
		days        map[string]bool
		streak, pos int
		today       bool
	}{
		{"never", map[string]bool{}, 0, 0, false},
		{"claimed yesterday, today open", run(1, 3), 3, 3, false},
		{"missed a day resets", run(2, 5), 0, 0, false},
		{"seventh day completes the cycle", run(0, 6), 7, 7, true},
		{"eighth day starts again", run(0, 7), 8, 1, true},
		{"after a full cycle, today open", run(1, 7), 7, 0, false},
	} {
		streak, today := streakFrom(tc.days, now)
		if streak != tc.streak || today != tc.today || cycleDay(streak, today) != tc.pos {
			t.Errorf("%s: streak=%d today=%v pos=%d", tc.name, streak, today, cycleDay(streak, today))
		}
	}
}

func TestRewardPrices(t *testing.T) {
	cfg := DefaultEconomyConfig()
	if p, err := spendPrice(cfg, ReasonRewardRedeem, RewardNotebook); err != nil || p != 120 {
		t.Fatalf("notebook price=%d err=%v", p, err)
	}
	if _, err := spendPrice(cfg, ReasonRewardRedeem, RefVideo); err == nil {
		t.Fatal("a resource class is not a reward")
	}
}
