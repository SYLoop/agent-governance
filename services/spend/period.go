package spend

import (
	"fmt"
	"time"
)

// Budget periods. Windows are half-open [start, end) in UTC.
const (
	PeriodDay   = "day"
	PeriodWeek  = "week"
	PeriodMonth = "month"
)

// PeriodWindow returns the UTC period that contains at.
// Weeks start on Monday. A timestamp exactly on a boundary belongs to the
// period that starts there.
func PeriodWindow(kind string, at time.Time) (start, end time.Time, err error) {
	if at.IsZero() {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: time is required", ErrValidation)
	}
	t := at.UTC()
	switch kind {
	case PeriodDay:
		start = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 0, 1), nil
	case PeriodWeek:
		midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		offset := (int(midnight.Weekday()) + 6) % 7
		start = midnight.AddDate(0, 0, -offset)
		return start, start.AddDate(0, 0, 7), nil
	case PeriodMonth:
		start = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("%w: period %q", ErrValidation, kind)
	}
}
