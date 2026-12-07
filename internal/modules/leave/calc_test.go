package leave_test

import (
	"testing"
	"time"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/leave"
)

func TestCalculateLeaveDaysHundredths(t *testing.T) {
	// 2026-01-05 is Monday, 2026-01-11 is Sunday (5 weekdays + 2 weekend days)
	mon := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	sun := time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC)

	holidays := map[string]bool{
		"2026-01-07": true, // Wednesday
	}

	// Exclude weekends + exclude holidays => 4 days (400)
	got, err := leave.CalculateLeaveDaysHundredths(mon, sun, false, true, holidays)
	if err != nil || got != 400 {
		t.Fatalf("expected 400, got %d (err=%v)", got, err)
	}

	// Half-day on Monday => 50
	got, err = leave.CalculateLeaveDaysHundredths(mon, mon, true, true, holidays)
	if err != nil || got != 50 {
		t.Fatalf("expected 50, got %d (err=%v)", got, err)
	}

	// Half-day on holiday => error
	wed := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	if _, err := leave.CalculateLeaveDaysHundredths(wed, wed, true, true, holidays); err == nil {
		t.Fatalf("expected error for half-day on holiday")
	}
}
