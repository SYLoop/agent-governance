package spend_test

import (
	"testing"
	"time"

	"github.com/yansigit/agent-governance/services/spend"
)

func TestPeriodWindows(t *testing.T) {
	sat := time.Date(2026, 12, 5, 15, 4, 5, 0, time.FixedZone("EST", -5*3600))
	dayStart, dayEnd, err := spend.PeriodWindow(spend.PeriodDay, sat)
	if err != nil {
		t.Fatal(err)
	}
	wantDay := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	if !dayStart.Equal(wantDay) || !dayEnd.Equal(wantDay.AddDate(0, 0, 1)) {
		t.Fatalf("day window %s .. %s", dayStart, dayEnd)
	}
	// 2026-12-05 is Saturday. ISO week starts Monday 2026-11-30.
	weekStart, weekEnd, err := spend.PeriodWindow(spend.PeriodWeek, sat)
	if err != nil {
		t.Fatal(err)
	}
	wantWeek := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if !weekStart.Equal(wantWeek) || !weekEnd.Equal(wantWeek.AddDate(0, 0, 7)) {
		t.Fatalf("week window %s .. %s", weekStart, weekEnd)
	}
	monthStart, monthEnd, err := spend.PeriodWindow(spend.PeriodMonth, sat)
	if err != nil {
		t.Fatal(err)
	}
	wantMonth := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if !monthStart.Equal(wantMonth) || !monthEnd.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month window %s .. %s", monthStart, monthEnd)
	}

	boundary := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	next, nextEnd, err := spend.PeriodWindow(spend.PeriodMonth, boundary)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Equal(boundary) || !nextEnd.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month boundary landed in %s .. %s", next, nextEnd)
	}
	prevEnd := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	prev, _, err := spend.PeriodWindow(spend.PeriodMonth, prevEnd)
	if err != nil {
		t.Fatal(err)
	}
	if !prev.Equal(wantMonth) {
		t.Fatalf("last second of December in %s", prev)
	}
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	wk, _, err := spend.PeriodWindow(spend.PeriodWeek, monday)
	if err != nil {
		t.Fatal(err)
	}
	if !wk.Equal(monday) {
		t.Fatalf("Monday 00:00 UTC week start = %s", wk)
	}
	if _, _, err := spend.PeriodWindow("quarter", sat); err == nil {
		t.Fatal("expected unknown period error")
	}
}
