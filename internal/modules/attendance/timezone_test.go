package attendance_test

import (
	"testing"
	"time"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/attendance"
)

func TestDeriveLocalAttendanceDate(t *testing.T) {
	// 2026-03-01T19:00:00Z is 2026-03-02 00:30:00 IST in Asia/Kolkata (+05:30)
	utc1 := time.Date(2026, 3, 1, 19, 0, 0, 0, time.UTC)
	d1, err := attendance.DeriveLocalAttendanceDate(utc1, "Asia/Kolkata")
	if err != nil {
		t.Fatalf("derive IST date: %v", err)
	}
	if d1.Format("2006-01-02") != "2026-03-02" {
		t.Fatalf("expected 2026-03-02 in Asia/Kolkata, got %s", d1.Format("2006-01-02"))
	}

	// Same UTC instant in America/New_York (EST, -05:00) is 2026-03-01 14:00:00
	d2, err := attendance.DeriveLocalAttendanceDate(utc1, "America/New_York")
	if err != nil {
		t.Fatalf("derive NY date: %v", err)
	}
	if d2.Format("2006-01-02") != "2026-03-01" {
		t.Fatalf("expected 2026-03-01 in America/New_York, got %s", d2.Format("2006-01-02"))
	}

	// DST spring-forward in America/New_York (2026-03-08 02:00 EST -> 03:00 EDT)
	// 2026-03-09T03:30:00Z is 2026-03-08 23:30:00 EDT (-04:00)
	dst := time.Date(2026, 3, 9, 3, 30, 0, 0, time.UTC)
	d3, err := attendance.DeriveLocalAttendanceDate(dst, "America/New_York")
	if err != nil {
		t.Fatalf("derive NY DST date: %v", err)
	}
	if d3.Format("2006-01-02") != "2026-03-08" {
		t.Fatalf("expected 2026-03-08 during EDT, got %s", d3.Format("2006-01-02"))
	}
}
