package leave

import (
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// CalculateLeaveDaysHundredths computes leave duration in hundredths of a day (e.g. 100 = 1.00, 50 = 0.50).
// No floating-point arithmetic is used.
func CalculateLeaveDaysHundredths(
	startDate, endDate time.Time,
	isHalfDay bool,
	excludeWeekends bool,
	holidays map[string]bool,
) (int64, error) {
	if endDate.Before(startDate) {
		return 0, fmt.Errorf("end_date cannot be before start_date")
	}

	if isHalfDay {
		if !startDate.Equal(endDate) {
			return 0, fmt.Errorf("half-day leave must have start_date equal to end_date")
		}
		if isNonWorkingDay(startDate, excludeWeekends, holidays) {
			return 0, fmt.Errorf("requested half-day falls on a weekend or holiday")
		}
		return 50, nil
	}

	var workingDays int64
	for d := startDate; !d.After(endDate); d = d.AddDate(0, 0, 1) {
		if !isNonWorkingDay(d, excludeWeekends, holidays) {
			workingDays++
		}
	}
	if workingDays == 0 {
		return 0, fmt.Errorf("requested date range contains zero working days")
	}
	return workingDays * 100, nil
}

func isNonWorkingDay(d time.Time, excludeWeekends bool, holidays map[string]bool) bool {
	if excludeWeekends {
		wd := d.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			return true
		}
	}
	if len(holidays) > 0 {
		if holidays[d.Format("2006-01-02")] {
			return true
		}
	}
	return false
}

// hundredthsToNumeric converts an exact integer hundredths value (e.g. 150 -> 1.50) to pgtype.Numeric.
func hundredthsToNumeric(h int64) pgtype.Numeric {
	return pgtype.Numeric{
		Int:   big.NewInt(h),
		Exp:   -2,
		Valid: true,
	}
}

// numericToHundredths converts pgtype.Numeric to exact integer hundredths.
func numericToHundredths(n pgtype.Numeric) (int64, error) {
	if !n.Valid || n.Int == nil {
		return 0, nil
	}
	v := new(big.Int).Set(n.Int)
	exp := n.Exp
	for exp > -2 {
		v.Mul(v, big.NewInt(10))
		exp--
	}
	for exp < -2 {
		v.Div(v, big.NewInt(10))
		exp++
	}
	return v.Int64(), nil
}

// formatHundredths formats 150 as "1.50".
func formatHundredths(h int64) string {
	sign := ""
	if h < 0 {
		sign = "-"
		h = -h
	}
	return fmt.Sprintf("%s%d.%02d", sign, h/100, h%100)
}

// parseDecimalToHundredths parses "12", "12.5", or "12.50" into exact hundredths without float64.
func parseDecimalToHundredths(raw string) (int64, error) {
	var r big.Rat
	if _, ok := r.SetString(raw); !ok {
		return 0, fmt.Errorf("invalid decimal %q", raw)
	}
	scaled := new(big.Rat).Mul(&r, big.NewRat(100, 1))
	if !scaled.IsInt() {
		return 0, fmt.Errorf("value %q has more than 2 decimal places", raw)
	}
	return scaled.Num().Int64(), nil
}
